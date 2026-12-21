"""Addressed owner game messages. Only typed game topics reach the tool-enabled Mate."""
import json
import os
import re
import secrets
import tempfile
import time

ID = re.compile(r"[a-f0-9]{16}")


def desktop(path):
    return path.parent.parent.name == "desktop-chat"


def fresh(letter, path):
    try:
        cutoff = int((path.parents[2] / ".chat-cutoff").read_text())
    except FileNotFoundError:
        cutoff = 0
    except (OSError, ValueError):
        return False
    if (letter.get("created_ns") or letter["created"] * 10**9) < cutoff:
        return False
    if desktop(path) and (letter.get("who") != "desktop" or not letter.get("session")):
        return False
    return 0 <= time.time() - letter["created"] <= (180 if letter.get("session") else 1800)


def forward(path, target, text, topic=""):
    """One hop, retaining the verified recipient, history and original deadline."""
    letter = json.loads(path.read_bytes())
    source = path.parent.name
    if (letter.get("via") or (source, target) not in
            {("crew", "guard"), ("crew", "mate"), ("mate", "crew")}):
        raise ValueError("invalid pilot handoff")
    if not fresh(letter, path):
        return "That request expired."
    directory = path.parent.parent / target
    directory.mkdir(mode=0o700, exist_ok=True)
    if sum(bool(ID.fullmatch(p.stem)) for p in directory.glob("*.json")) >= 32:
        return f"{target.title()}'s inbox is full. Try again later."
    letter.update(id=path.stem if desktop(path) else secrets.token_hex(8), body=target, text=text, topic=topic, via=source)
    with tempfile.NamedTemporaryFile(dir=directory, delete=False, mode="w") as out:
        json.dump(letter, out)
    os.replace(out.name, directory / (letter["id"] + ".json"))
    return f"Sent to {target.title()}. Watch for a private reply."


def pending(pilot, body):
    # Merge both queues by original send time. Replies stay in the originating tree.
    return sorted(_pending(pilot / "bot-chat" / body, body) +
                  _pending(pilot / "desktop-chat" / body, body))


def _pending(directory, body):
    found = []
    for path in directory.glob("*.json"):
        if not ID.fullmatch(path.stem) or path.with_suffix(".reply.json").exists():
            continue
        try:
            message = json.loads(path.read_bytes())
            if (message["id"] == path.stem and message["body"] == body and
                    isinstance(message["text"], str) and fresh(message, path)):
                found.append((message.get("created_ns") or message["created"] * 10**9, path, message["text"]))
        except (KeyError, OSError, ValueError, TypeError):
            continue
    return found


def current(path):
    try:
        return fresh(json.loads(path.read_bytes()), path)
    except (OSError, ValueError, TypeError, KeyError):
        return False


def snapshot(pilot, body, observation):
    """Only export a small fixed view of Crew's latest successful poll."""
    if body != "crew" or observation.get("victory"):
        return
    plan = observation["plan"]
    data = {"at": int(time.time()), "tick": observation["tick"],
            "plan": str(plan.get("state", ""))[:60], "doing": str(plan.get("doing", ""))[:200],
            "name": str(plan.get("name", ""))[:100], "step": plan.get("step"),
            "steps": plan.get("steps"), "elapsed_ticks": plan.get("elapsed"),
            "error": str(plan.get("error", ""))[:200],
            "alerts": [str(a)[:180] for a in observation.get("alerts", [])[:3]]}
    try:
        root = pilot / "desktop-chat"
        root.mkdir(mode=0o700, exist_ok=True)
        with tempfile.NamedTemporaryFile(dir=root, delete=False, mode="w") as out:
            json.dump(data, out)
        os.replace(out.name, root / "status.json")
    except OSError:
        pass  # Monitoring must never interrupt play.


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
    if haul and "?" not in text:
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
    if inspect and not ("?" in text and inspect[1] == "prioritize"):
        verb, topic = inspect.groups()
        return ("Report on" if verb.startswith("how") else verb.capitalize()) + " " + topic + "."
    return None
