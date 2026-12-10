#!/usr/bin/env python3
"""Print campaign EPM mailbox orders Mate has not seen yet, once each.

Usage: pilot_orders.py PILOT [--peek]   (--peek: exit 0 if any are waiting, print nothing)

The `mate` wrapper runs this after every command, on stderr, so urgent orders arrive within
one command instead of at Mate's next milestone.
"""
from pathlib import Path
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
