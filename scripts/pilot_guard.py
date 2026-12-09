#!/usr/bin/env python3
"""Fair-play gate in front of each pilot body's bridge command.

Usage: pilot_guard.py PILOT_HOME BODY check ARGS...   -> exit 0 to allow, 3 to refuse
       pilot_guard.py PILOT_HOME BODY spent ARGS...   -> debit hand-crafts after a sent plan

The hand-craft budget lives in PILOT_HOME/BODY.crafts-left (an integer). When the
file is absent the body is ungated. Any hand-craft path (plan steps `craft` and
`make`, directives, jobs) is refused once a request would exceed what is left.
Console access is limited to read-only `/sc` queries.
"""

import json
from pathlib import Path
import re
import sys

CRAFT_VERBS = ("craft", "make")
# Lua that changes the world. Read-only probes print state and touch none of these.
WRITES = re.compile(
    r"create_entity|teleport|(?<!table)\.insert\s*[{(]|(?<!table)\.remove\s*[{(]|\.remove_item|\.destroy|\.die\s*\(|"
    r"cheat_mode|clear_items|\.mine\s*\(|add_research|\.researched\s*=(?!=)|research_progress\s*=(?!=)|"
    r"set_recipe|\.order_|\.revive|\.set_tiles|\.clone|\.health\s*=(?!=)|\.active\s*=(?!=)|game\.speed|"
    r"\.insert_fluid|\.set_ingredients|\.amount\s*=(?!=)|\.set_item"
)


def crafts_requested(args):
    """Items this command could hand-craft, or None when it is not a plan."""
    if len(args) >= 3 and args[0] == "call" and args[1] == "run_plan":
        plan = json.loads(args[2])
        return sum(int(step.get("count", 1)) for step in plan.get("steps", []) if step.get("do") in CRAFT_VERBS)
    return None


def check(left, args):
    if not args:
        return None
    if args[0] == "exec":
        command = " ".join(args[1:]).strip()
        if not command.startswith("/sc "):
            return "only read-only /sc queries are allowed"
        if WRITES.search(command):
            return "console writes are not fair play; act through body verbs"
        return None
    if left is None:
        return None
    if args[0] == "directive" or (args[0] == "call" and len(args) > 1 and args[1] in ("request", "job_build", "job_make", "craft")):
        if left <= 0:
            return "directives and jobs can hand-craft; the hand-craft budget is spent"
        return None
    try:
        wanted = crafts_requested(args)
    except (ValueError, TypeError, AttributeError) as error:
        return f"unreadable plan: {error}"
    if wanted and wanted > left:
        return (f"Lazy Bastard: this plan hand-crafts {wanted} items but {left} remain. "
                "Set an assembler to the recipe and take its output instead.")
    return None


def main(argv):
    pilot, body, mode, args = Path(argv[1]), argv[2], argv[3], argv[4:]
    budget = pilot / f"{body}.crafts-left"
    left = int(budget.read_text().strip()) if budget.exists() else None
    if mode == "check":
        reason = check(left, args)
        if reason:
            print(f"refused by pilot guard: {reason}")
            return 3
        return 0
    if mode == "spent" and left is not None:
        wanted = crafts_requested(args) or 0
        if wanted:
            budget.write_text(f"{max(0, left - wanted)}\n")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
