#!/usr/bin/env python3
"""A small always-on-top "Next" button pinned to the Factorio viewer's top-right corner.

Each click moves the viewer's camera to the next body (Crew -> Mate -> Crew) through the
mod's camera_next remote call. The label shows who is being followed. The viewer itself
stays view-only; this button is the only control.

Usage: python3 scripts/camera_button.py [--player quartermeat]
"""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import GLib, Gtk  # noqa: E402

STATE = Path(os.environ.get("CREWMATE_CAMPAIGN_HOME", Path.home() / ".local/share/crewmate-campaign"))
RCON = os.environ.get("CREWMATE_CAMPAIGN_RCON", "127.0.0.1:27016")


def call(name, argument):
    env = {**os.environ, "CREWMATE_RCON_PASSWORD": (STATE / "rcon-password").read_text().strip()}
    out = subprocess.run([str(STATE / "crewmate"), "-rcon", RCON, "call", name, json.dumps(argument)],
                         env=env, capture_output=True, text=True, timeout=10)
    if out.returncode:
        raise RuntimeError((out.stderr or out.stdout).strip()[:120])
    return json.loads(out.stdout)


def viewer_corner():
    """Top-right corner of the VNC viewer window, or None when it is not on screen."""
    try:
        ids = subprocess.run(["xdotool", "search", "--class", "vncviewer"], capture_output=True, text=True).stdout.split()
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
        super().__init__(title="Factorio camera")
        self.player = player
        self.set_decorated(False)
        self.set_keep_above(True)
        self.set_skip_taskbar_hint(True)
        self.set_accept_focus(False)
        self.button = Gtk.Button(label="Next ▶")
        self.button.set_tooltip_text("Move the camera to the next crewmate")
        self.button.connect("clicked", self.next)
        self.add(self.button)
        self.refresh()
        GLib.timeout_add_seconds(5, self.place)
        self.place()

    def label(self, state):
        who = (state.get("target") or "crew").capitalize()
        self.button.set_label(f"Next ▶  ({who})")

    def refresh(self):
        try:
            self.label(call("camera_status", {"player": self.player}))
        except (RuntimeError, OSError, ValueError, subprocess.TimeoutExpired):
            self.button.set_label("Next ▶  (offline)")

    def next(self, _widget):
        try:
            state = call("camera_next", {"player": self.player})
            self.label(state)
        except (RuntimeError, OSError, ValueError, subprocess.TimeoutExpired) as error:
            self.button.set_label("Next ▶  (" + str(error)[:24] + ")")

    def place(self):
        corner = viewer_corner()
        if corner:
            width, _ = self.get_size()
            self.move(corner[0] - width - 6, corner[1] + 6)
        return True  # keep following the viewer if it moves


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--player", default="quartermeat")
    args = parser.parse_args()
    window = Button(args.player)
    window.connect("destroy", Gtk.main_quit)
    window.show_all()
    Gtk.main()


if __name__ == "__main__":
    main()
