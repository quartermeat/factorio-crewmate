"""Addressed owner game messages. Only typed game topics reach the tool-enabled Mate."""
import json
import os
import re
import tempfile
import time

ID = re.compile(r"[a-f0-9]{16}")
def pending(pilot, body):
    directory = pilot / "bot-chat" / body
    found = []
    for path in directory.glob("*.json"):
        if not ID.fullmatch(path.stem) or path.with_suffix(".reply.json").exists():
            continue
        try:
            message = json.loads(path.read_bytes())
            if (message["id"] == path.stem and message["body"] == body and
                    isinstance(message["text"], str) and 0 <= time.time() - message["created"] <= 1800):
                found.append((message["created"], path, message["text"]))
        except (KeyError, OSError, ValueError, TypeError):
            continue
    return sorted(found)


def claim(path):
    try:
        fd = os.open(path.with_suffix(".claimed"), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    except FileExistsError:
        return False
    os.close(fd)
    return True


def answer(path, text):
    payload = {"id": path.stem, "body": path.parent.name, "text": " ".join(text.split())[:400]}
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False, mode="w") as out:
        json.dump(payload, out)
    os.replace(out.name, path.with_suffix(".reply.json"))


def mate_instruction(text):
    value = " ".join(text.lower().split()).rstrip("!?.")
    haul = re.fullmatch(
        r"(?:please )?(fetch|deliver|bring|mine) ([1-9][0-9]{0,2}) "
        r"(coal|stone|iron ore|copper ore|iron plates?|copper plates?|red packs?)"
        r"(?: to (?:(chest|machine|lab) ([1-9][0-9]{0,8})|"
        r"\(\s*(-?[0-9]{1,4})\s*,\s*(-?[0-9]{1,4})\s*\)))?", value)
    if haul:
        verb, count, item, entity, unit, x, y = haul.groups()
        destination = ""
        if unit:
            destination = f" to {entity} {int(unit)}"
        elif x is not None:
            destination = f" to ({int(x)}, {int(y)})"
        return f"{verb.capitalize()} {int(count)} {item}{destination} within your existing game permissions."
    if value in ("hi", "hey", "hello", "how are you"):
        return "Greet the owner and briefly describe your game activity."
    if value in ("what are you doing", "what are you working on", "what is your plan"):
        return "Report your current task and plan."
    if value in ("what are you carrying", "what do you need", "what is blocking you"):
        return "Report your inventory and current blockers."
    inspect = re.fullmatch(
        r"(?:please )?(check|inspect|report on|prioritize|how is|how is the) "
        r"(iron production|iron|copper production|research|science supply|power|fuel supply|turret supplies|your inventory|your plan)", value)
    if inspect:
        verb, topic = inspect.groups()
        return ("Report on" if verb.startswith("how") else verb.capitalize()) + " " + topic + "."
    return None
