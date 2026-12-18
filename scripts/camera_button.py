#!/usr/bin/env python3
"""Switch the private Factorio viewer between spectator and character control."""

import argparse
import json
import os
from pathlib import Path
import re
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
            if {"-ViewOnly=0", "localhost::5903", str(VIEW / "vncpasswd"),
                    "-AcceptClipboard=0", "-SendClipboard=0"}.issubset(args):
                return client, pid
    raise RuntimeError("Waiting for interactive viewer")


def gate(enabled):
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
    remote("-sync", "-R", "noviewonly" if enabled else "viewonly")
    if remote("-Q", "viewonly") != f"ans=viewonly:{int(not enabled)}":
        raise RuntimeError("Input switch failed")


class Camera:
    def __init__(self, player):
        self.player = player
        self.active = None
        self.follow = {"target": "crew"}
        self.lock()

    def lock(self):
        self.active = None
        gate(False)

    def request(self, name, **extra):
        state = call("camera_" + name, {"player": self.player, **extra})
        if not state.get("connected") or state.get("player") != self.player:
            raise RuntimeError("Player offline")
        if state["following"]:
            self.follow = {"target": state["target"], "zoom": state["zoom"]}
        return state

    def update(self, action=None):
        try:
            current = session()
            if self.active and current != self.active:
                self.lock()
            state = self.request("status")
            if self.active and state["following"]:
                self.lock()
            if action == "Next":
                if self.active or not state["following"]:
                    raise RuntimeError("Not spectating")
                state = self.request("next")
            elif action == "Spectate":
                self.lock()
                state = self.request("follow", **self.follow)
            elif action in ("Play", "Spawn & Play"):
                if action == "Spawn & Play":
                    if self.player != "quartermeat" or state["has_original_character"] or state["controller"] != 5:
                        raise RuntimeError("Refresh player state")
                    spawn()
                    state = self.request("status")
                elif state["following"] and state["has_original_character"]:
                    state = self.request("stop")
                if state["following"] or state["controller"] != 1 or current != session():
                    raise RuntimeError("Character unavailable")
                gate(True)
                self.active = current
            return state
        except ERRORS:
            self.lock()
            raise


def viewer_corner(pid):
    """Top-right corner of the VNC viewer window, or None when it is not on screen."""
    try:
        ids = subprocess.run(["xdotool", "search", "--onlyvisible", "--all", "--pid", pid, "--name", "TigerVNC"], capture_output=True, text=True).stdout.split()
        for window in ids:
            geo = subprocess.run(["xdotool", "getwindowgeometry", window], capture_output=True, text=True).stdout
            pos = re.search(r"Position: (-?\d+),(-?\d+)", geo)
            size = re.search(r"Geometry: (\d+)x(\d+)", geo)
            if pos and size and int(size.group(1)) > 200:
                return int(pos.group(1)) + int(size.group(1)), int(pos.group(2))
    except OSError:
        pass
    return None


class Button(Gtk.Window):
    def __init__(self, player):
        # A popup is placed exactly where we put it: the window manager does not tile,
        # resize or decorate it.
        super().__init__(type=Gtk.WindowType.POPUP, title="Factorio camera")
        self.camera = Camera(player)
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
        GLib.timeout_add_seconds(3, self.refresh)
        self.refresh()

    def click(self, button):
        self.refresh("Next" if button == self.next else button.get_label())

    def refresh(self, action=None):
        try:
            state = self.camera.update(action)
            playing = bool(self.camera.active)
            following = state["following"]
            missing = state["controller"] == 5 and not state["has_original_character"]
            self.next.set_sensitive(following)
            self.next.set_label("Next " + state["target"].capitalize() if following else "Next")
            self.next.set_tooltip_text("Following " + state["target"].capitalize() if following else None)
            self.toggle.set_label("Spectate" if playing else "Spawn & Play" if missing else "Play")
            self.toggle.set_tooltip_text("Create a new character at spawn" if missing else None)
            self.toggle.set_sensitive(True)
        except ERRORS as error:
            self.next.set_label("Failed" if action else "Offline")
            self.next.set_sensitive(False)
            self.toggle.set_label("Retry")
            self.toggle.set_tooltip_text(str(error))
            print("Camera:", error, flush=True)
        self.place()
        return True

    def place(self):
        try:
            corner = viewer_corner(session()[1])
        except ERRORS:
            corner = None
        if corner:
            self.move(corner[0] - FROM_RIGHT, corner[1] + FROM_TOP)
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
        gate(False)
        return
    window = Button(args.player)
    window.connect("destroy", Gtk.main_quit)
    try:
        Gtk.main()
    finally:
        window.camera.lock()


if __name__ == "__main__":
    main()
