#!/usr/bin/env python3
"""Print campaign EPM mailbox orders Mate has not seen yet, once each.

Usage: pilot_orders.py PILOT [--peek]   (--peek: exit 0 if any are waiting, print nothing)

The `mate` wrapper runs this after every command, on stderr, so urgent orders arrive within
one command instead of at Mate's next milestone.
"""
from pathlib import Path
import json
import pilot_inbox
import re
import sys


def unseen(text, offset):
    """EPM-to-Mate messages in text[offset:]; messages start at a '**From:' line."""
    if offset > len(text):  # the mailbox was reset for a new world
        offset = 0
    return [m.strip() for m in re.split(r"(?m)^(?=\*\*From:)", text[offset:])
            if re.match(r"\*\*From: campaign EPM; To: [^*]*Mate", m)]


def main():
    pilot = Path(sys.argv[1])
    addressed = pilot_inbox.pending(pilot, "mate")
    if sys.argv[2:3] == ["--reply"]:
        if len(sys.argv) < 5:
            return 2
        for _, path, _ in addressed:
            if path.stem == sys.argv[3] and path.with_suffix(".claimed").exists():
                pilot_inbox.answer(path, " ".join(sys.argv[4:]))
                return 0
        return 1
    if "--peek" in sys.argv:
        if any(not path.with_suffix(".claimed").exists() for _, path, _ in addressed):
            return 0
    else:
        for _, path, message in addressed:
            if pilot_inbox.claim(path) and pilot_inbox.current(path):
                task = pilot_inbox.mate_instruction(message)
                if pilot_inbox.desktop(path):
                    if json.loads(path.read_bytes()).get("mode") != "order":
                        pilot_inbox.answer(path, "No order authorized.")
                        continue
                if task:
                    print(f"Private owner game request. Answer only via mate reply, never quote the request publicly: {task} Reply in game using mate reply {path.stem} 'your answer'.")
                else:
                    # Unrestricted conversation stays out of the tool-enabled pilot.
                    try:
                        reply = pilot_inbox.forward(path, "crew", message, topic="mate")
                    except (OSError, ValueError):
                        reply = "I couldn't send that question to Crew."
                    pilot_inbox.answer(path, reply)
    mailbox, seen = pilot / "mailbox.md", pilot / "mate.orders-seen"
    if not mailbox.exists():
        return 1
    text = mailbox.read_text()
    try:
        offset = int(seen.read_text())
    except (OSError, ValueError):
        offset = len(text)  # first run: the backlog is already in the mailbox Mate reads
        seen.write_text(str(offset))
    orders = unseen(text, offset)
    if "--peek" in sys.argv:
        return 0 if orders else 1
    for order in orders:
        print("NEW EPM ORDER (act on it before your next plan):\n" + order)
    seen.write_text(str(len(text)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
