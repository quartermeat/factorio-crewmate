#!/usr/bin/env python3
"""Switch between the private spectator viewer and native Factorio."""

import argparse
import json
import os
from pathlib import Path
import re
import math
import subprocess

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import GLib, Gtk  # noqa: E402

# Factorio's top-right HUD in the 858x696 viewer: research progress at y 5-37, the
# map-toggle button rows at y 42-103, the minimap below. The button covers only the
# toggle rows (owner ruling 2026-12-09: never the research progress or the map).
WIDTH, HEIGHT = 176, 34
FROM_RIGHT, FROM_TOP = 182, 55

STATE = Path(os.environ.get("CREWMATE_CAMPAIGN_HOME", Path.home() / ".local/share/crewmate-campaign"))
RCON = os.environ.get("CREWMATE_CAMPAIGN_RCON", "127.0.0.1:27016")


VIEW = Path.home() / ".local/state/factorio-view"
ERRORS = (KeyError, TypeError, RuntimeError, OSError, ValueError, subprocess.SubprocessError)


def bridge(*args):
    env = {**os.environ, "CREWMATE_RCON_PASSWORD": (STATE / "rcon-password").read_text().strip()}
    out = subprocess.run([str(STATE / "crewmate"), "-rcon", RCON, *args],
                         env=env, capture_output=True, text=True, timeout=4)
    if out.returncode:
        raise RuntimeError("Game command failed")
    return out.stdout.strip()


def call(name, argument):
    return json.loads(bridge("call", name, json.dumps(argument)))


def spawn():
    # Fixed command. Never interpolate player names or chat into the console.
    command = """
        local p=game.get_player("quartermeat")
        if not p or not p.connected then return rcon.print("Player offline") end
        if p.character or #p.get_associated_characters()>0 then return rcon.print("Character exists") end
        if p.controller_type~=defines.controllers.spectator or p.ticks_to_respawn then
            return rcon.print("Cannot spawn in current state")
        end
        local s=game.surfaces.nauvis
        local pos=s.find_non_colliding_position("character",p.force.get_spawn_position(s),32,0.5)
        if not pos then return rcon.print("Spawn blocked") end
        if s.count_entities_filtered{force="enemy",position=pos,radius=48}>0 then
            return rcon.print("Enemies near spawn")
        end
        local function camera(fn,arg)
            return helpers.json_to_table(remote.call("crewmate",fn,arg or {player=p.name}))
        end
        local status=camera("camera_status")
        if not status.ok then return rcon.print("Camera unavailable") end
        local old=status.result
        if old.has_original_character then return rcon.print("Saved character exists") end
        local body=s.create_entity{name="character",position=pos,force=p.force}
        if not body then return rcon.print("Spawn blocked") end
        local ok,err=pcall(function()
            if old.following and not camera("camera_stop").ok then error("Cannot stop camera") end
            if p.character then error("Character restored") end
            p.set_controller{type=defines.controllers.character,character=body}
        end)
        if p.character==body then return rcon.print("created") end
        if body.valid and not body.player then body.destroy() end
        if old.following and not p.character then
            local restored=camera("camera_follow",{player=p.name,target=old.target,zoom=old.zoom})
            if not restored.ok then return rcon.print("Spawn and camera restore failed") end
        end
        rcon.print(ok and "Character attachment failed" or tostring(err))
    """
    reply = bridge("exec", "/sc " + " ".join(command.split()))
    if reply != "created":
        raise RuntimeError(reply or "No spawn response")


def process(pid):
    if not pid.isdecimal():
        raise RuntimeError("Invalid viewer PID")
    return (Path("/proc") / pid / "cmdline").read_bytes().decode().split("\0")


def session():
    client = (VIEW / "client.pid").read_text().strip()
    if str(VIEW / "client/config.ini") not in process(client):
        raise RuntimeError("Client offline")
    viewer = subprocess.check_output(["systemctl", "--user", "show", "factorio-watch-local.service",
                                      "-p", "ControlGroup", "--value"], text=True, timeout=2).strip()
    if viewer.endswith("/factorio-watch-local.service"):
        for pid in (Path("/sys/fs/cgroup") / viewer.lstrip("/") / "cgroup.procs").read_text().split():
            args = process(pid)
            if {"-ViewOnly", "localhost::5903", str(VIEW / "vncpasswd"),
                    "-AcceptClipboard=0", "-SendClipboard=0"}.issubset(args):
                return client, pid
    raise RuntimeError("Waiting for spectator viewer")


def lock():
    pid = (VIEW / "vnc.pid").read_text().strip()
    args = process(pid)
    auth = str(VIEW / "Xauthority")
    if not {"-localhost", "-viewonly", "-nosel", "-rfbauth", str(VIEW / "vncpasswd"),
            "-display", ":3", "-auth", auth, "-rfbport", "5903"}.issubset(args):
        raise RuntimeError("Unexpected VNC server")
    def remote(*options):
        return subprocess.check_output(["/usr/bin/x11vnc", "-display", ":3", *options],
                                       env={**os.environ, "XAUTHORITY": auth},
                                       text=True, timeout=3, stderr=subprocess.DEVNULL).strip()
    remote("-sync", "-R", "viewonly")
    if remote("-Q", "viewonly") != "ans=viewonly:1":
        raise RuntimeError("Input switch failed")


PLAY = Path.home() / ".local/state/factorio-pilot/bin/factorio-play"
RETURN = VIEW / "camera-return.json"


def native(command):
    result = subprocess.run([str(PLAY), command], capture_output=True, text=True, timeout=5)
    if result.returncode:
        raise RuntimeError(result.stderr.strip() or f"Native {command} failed")
    if command == "status":
        return int(result.stdout.strip())


class Camera:
    def __init__(self, player):
        self.player = player
        self.pid = -1
        self.viewer = None
        self.follow = {"target": "crew"}
        lock()
        # Keep the target through overlay restarts and manual client exits.
        if RETURN.exists() and player == "quartermeat":
            self.follow = json.loads(RETURN.read_text())

    def request(self, name, **extra):
        state = call("camera_" + name, {"player": self.player, **extra})
        if not state.get("connected") or state.get("player") != self.player:
            raise RuntimeError("Player offline")
        if state["following"]:
            self.follow = {"target": state["target"], "zoom": state["zoom"]}
        return state

    def update(self, action=None):
        self.pid = native("status")
        if self.pid == -1:
            return None
        if self.pid > 0:
            self.viewer = None
            if action == "Spectate":
                if not self.request("follow", **self.follow)["following"]:
                    raise RuntimeError("Camera unavailable")
                native("spectate")
                self.pid = -1
            return None

        self.viewer = None
        # Restore after a verified private reconnect, even without a free desktop cell.
        if RETURN.exists() and self.player == "quartermeat":
            state = self.request("status")
            if not state["following"]:
                state = self.request("follow", **self.follow)
                if not state["following"]:
                    raise RuntimeError("Camera unavailable")
            RETURN.unlink()
            self.viewer = session()[1]
            return state
        current = session()
        self.viewer = current[1]
        state = self.request("status")
        if action == "Next":
            if not state["following"]:
                raise RuntimeError("Not spectating")
            return self.request("next")
        if action not in ("Play", "Spawn & Play"):
            return state
        if self.player != "quartermeat":
            raise RuntimeError("Native player mismatch")
        if action == "Spawn & Play":
            if state["has_original_character"] or state["controller"] != 5:
                raise RuntimeError("Refresh player state")
        elif state["following"] and not state["has_original_character"]:
            raise RuntimeError("Character unavailable")
        pending = RETURN.with_suffix(".tmp")
        pending.write_text(json.dumps(self.follow))
        pending.replace(RETURN)
        if action == "Spawn & Play":
            spawn()
            state = self.request("status")
        elif state["following"]:
            state = self.request("stop")
        if state["following"] or state["controller"] != 1 or current != session():
            raise RuntimeError("Character unavailable")
        native("play")
        self.pid = -1
        return None


def native_position(pid, width):
    """Small top-centre control, only while the native client owns focus."""
    try:
        lines = subprocess.check_output(
            ["xdotool", "getactivewindow", "getwindowpid", "%1", "getwindowgeometry", "--shell", "%1"],
            text=True, stderr=subprocess.DEVNULL, timeout=1).splitlines()
        if lines and lines[0] == str(pid):
            geo = dict(line.split("=", 1) for line in lines[1:])
            return int(geo["X"]) + (int(geo["WIDTH"]) - width) // 2, int(geo["Y"]) + 4
    except ERRORS:
        pass
    return None


def viewer_corner(pid):
    """Top-right corner of the VNC viewer window, or None when it is not on screen."""
    try:
        ids = subprocess.run(["xdotool", "search", "--onlyvisible", "--all", "--pid", pid, "--name", "TigerVNC"], capture_output=True, text=True).stdout.split()
        for window in ids:
            geo = subprocess.run(["xdotool", "getwindowgeometry", window], capture_output=True, text=True).stdout
            pos = re.search(r"Position: (-?\d+),(-?\d+)", geo)
            size = re.search(r"Geometry: (\d+)x(\d+)", geo)
            if pos and size and int(size.group(1)) > 200:
                return int(pos.group(1)) + int(size.group(1)), int(pos.group(2)), window
    except OSError:
        pass
    return None


class Button(Gtk.Window):
    def __init__(self, player):
        # A popup is placed exactly where we put it: the window manager does not tile,
        # resize or decorate it.
        super().__init__(type=Gtk.WindowType.POPUP, title="Factorio camera")
        self.camera = Camera(player)
        self.input_process = None
        self.input_window = None
        self.held = set()
        GLib.timeout_add(60, self.navigate)
        self.set_accept_focus(False)
        self.set_size_request(WIDTH, HEIGHT)
        self.set_resizable(False)
        row = Gtk.Box(spacing=2)
        self.next = Gtk.Button(label="Next")
        self.toggle = Gtk.Button(label="Play")
        css = Gtk.CssProvider()
        css.load_from_data(b"button {padding: 1px 4px; min-width: 0; font-size: 13px;}")
        for button in (self.next, self.toggle):
            button.get_style_context().add_provider(css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
            button.connect("clicked", self.click)
            row.pack_start(button, True, True, 0)
        self.add(row)
        GLib.timeout_add_seconds(2, self.refresh)
        GLib.timeout_add(250, self.track_native)
        self.refresh()

    def click(self, button):
        self.refresh("Next" if button == self.next else button.get_label())

    def refresh(self, action=None):
        try:
            state = self.camera.update(action)
            playing = self.camera.pid > 0
            self.next.set_no_show_all(playing)
            self.next.set_visible(not playing)
            self.set_size_request(90 if playing else WIDTH, HEIGHT)
            self.resize(90 if playing else WIDTH, HEIGHT)
            if state is None:
                self.toggle.set_label("Spectate" if playing else "Switching…")
                self.toggle.set_sensitive(playing)
                self.toggle.set_tooltip_text(None)
                self.next.set_sensitive(False)
                self.place()
                return True
            following = state["following"]
            missing = state["controller"] == 5 and not state["has_original_character"]
            self.next.set_sensitive(following)
            self.next.set_label("Next " + state["target"].capitalize() if following else "Next")
            self.next.set_tooltip_text("Following " + state["target"].capitalize() if following else None)
            self.toggle.set_label("Spawn & Play" if missing else "Play")
            self.toggle.set_tooltip_text("Create a new character at spawn" if missing else None)
            self.toggle.set_sensitive(True)
        except ERRORS as error:
            self.next.set_label("Failed" if action else "Offline")
            self.next.set_sensitive(False)
            self.toggle.set_label("Spectate" if self.camera.pid > 0 else "Retry")
            self.toggle.set_sensitive(True)
            self.toggle.set_tooltip_text(str(error))
            print("Camera:", error, flush=True)
        self.place()
        return True

    def bind_input(self, window):
        if window == self.input_window and (not window or self.input_process.poll() is None):
            return
        if self.input_process:
            if self.input_process.poll() is None:
                self.input_process.terminate()
            self.input_process.wait()
            self.input_process.stdout.close()
        self.held.clear()
        self.input_window = window
        self.input_process = None
        if window:
            self.input_process = subprocess.Popen(
                [str(PLAY.with_name("factorio-watch")), "input", window], stdout=subprocess.PIPE)
            os.set_blocking(self.input_process.stdout.fileno(), False)

    def navigate(self):
        if not self.input_process or self.input_process.poll() is not None:
            self.held.clear()
            return True
        wheel = 0
        tapped = set()
        for line in (self.input_process.stdout.read() or b"").splitlines():
            if line == b"reset":
                self.held.clear()
                tapped.clear()
                wheel = 0
            elif line in (b"+", b"-"):
                wheel += 1 if line == b"+" else -1
            elif line.startswith(b">"):
                self.held.add(line[1:])
                tapped.add(line[1:])
            elif line.startswith(b"<"):
                self.held.discard(line[1:])
        keys = self.held | tapped
        dx = int(b"d" in keys) - int(b"a" in keys)
        dy = int(b"s" in keys) - int(b"w" in keys)
        if dx or dy or wheel:
            length = max(1, math.hypot(dx, dy))
            try:
                self.camera.request("navigate", dx=dx / length, dy=dy / length, wheel=max(-8, min(8, wheel)))
            except ERRORS as error:
                self.held.clear()
                print("Camera navigation:", error, flush=True)
        return True

    def track_native(self):
        if self.camera.pid > 0:
            self.place()
        return True

    def place(self):
        position = None
        window = None
        if self.camera.pid > 0:
            position = native_position(self.camera.pid, self.get_size()[0])
        elif self.camera.viewer:
            corner = viewer_corner(self.camera.viewer)
            if corner:
                window = corner[2]
                position = corner[0] - FROM_RIGHT, corner[1] + FROM_TOP
        self.bind_input(window)
        if position:
            self.move(*position)
            if not self.get_visible():
                self.show_all()
            if self.get_window():
                self.get_window().raise_()
        elif self.get_visible():
            self.hide()  # no viewer on screen: no floating button
        return True  # keep following the viewer if it moves


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--player", default="quartermeat")
    parser.add_argument("--lock", action="store_true")
    args = parser.parse_args()
    if args.lock:
        lock()
        return
    window = Button(args.player)
    window.connect("destroy", Gtk.main_quit)
    try:
        Gtk.main()
    finally:
        lock()


if __name__ == "__main__":
    main()
