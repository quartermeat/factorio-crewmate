#!/usr/bin/env python3
"""One bounded Carl decision per fresh observation of the existing Crew world."""

import json
import math
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time


HOME = Path.home()
STATE = Path(os.environ.get("CREWMATE_CAMPAIGN_HOME", HOME / ".local/share/crewmate-campaign"))
PILOT = Path(os.environ.get("CREWMATE_PILOT_HOME", HOME / ".local/state/factorio-pilot"))
BRIDGE = STATE / "crewmate"
CARL = Path(os.environ.get("PILOT_CARL_BIN", HOME / ".local/bin/carl"))
RCON = os.environ.get("CREWMATE_CAMPAIGN_RCON", "127.0.0.1:27016")
PAUSE = int(os.environ.get("PILOT_CARL_PAUSE", "45"))
FAIL_PAUSE = int(os.environ.get("PILOT_CARL_FAIL_PAUSE", "180"))



def stop():
    return (PILOT / "STOP").exists()


def record(kind, **fields):
    PILOT.mkdir(parents=True, exist_ok=True)
    with (PILOT / "carl-events.jsonl").open("a") as out:
        out.write(json.dumps({"time": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "kind": kind, **fields}) + "\n")
    print(f"Carl pilot: {kind}: {fields.get('decision', fields.get('message', fields.get('reason', '')))}", flush=True)


def game(args):
    env = os.environ.copy()
    env["CREWMATE_RCON_PASSWORD"] = (STATE / "rcon-password").read_text().strip()
    command = [str(BRIDGE), "-rcon", RCON, "-body", "crew", *args]
    result = subprocess.run(command, env=env, text=True, capture_output=True, timeout=15)
    if result.returncode:
        raise RuntimeError(result.stderr.strip()[:400] or f"bridge exit {result.returncode}")
    return result.stdout.strip()


def call(name, argument=None):
    raw = game(["call", name, json.dumps(argument or {})])
    return json.loads(raw)


# Fixed read-only probe. Compact records keep model input independent of save age.
MACHINES = """local a={} local f=game.forces.player local function items(i)
 local t={} if i then for _,s in pairs(i.get_contents()) do t[s.name]=s.count end end return t end
 for _,e in pairs(game.surfaces[1].find_entities_filtered{force=f,type={"lab","assembling-machine","container","furnace"}}) do
 local m={id=e.unit_number,name=e.name,x=e.position.x,y=e.position.y}
 if e.type=="lab" then m.input=items(e.get_inventory(defines.inventory.lab_input))
 elseif e.type=="container" then m.output=items(e.get_inventory(defines.inventory.chest))
 else m.output=items(e.get_output_inventory()) if e.type=="assembling-machine" then
 local r=e.get_recipe() if r then m.recipe=r.name m.input=items(e.get_inventory(defines.inventory.crafter_input)) end end end
 a[#a+1]=m end rcon.print(helpers.table_to_json(a))"""


def query(script):
    raw = game(["exec", "/sc " + " ".join(script.splitlines())])
    try:
        return json.loads(raw)
    except ValueError as error:
        raise ValueError("Factorio probe failed: " + raw[:260]) from error


def observe():
    victory = game(["exec", "/sc rcon.print(tostring(game.finished or game.finished_but_continuing))"])
    if victory == "true":
        return {"victory": True}
    status = call("status")
    research = call("research_state")
    plan = call("plan_status")
    required_packs = query("local a={} local r=game.forces.player.current_research if r then for _,v in pairs(r.research_unit_ingredients) do a[#a+1]=v.name end end rcon.print(helpers.table_to_json(a))")
    machines = query(MACHINES)
    for machine in machines:
        for key in ("input", "output"):
            if key in machine and not machine[key]:
                machine[key] = {}
    mailbox = PILOT / "mailbox.md"
    return {
        "victory": False,
        "tick": status["tick"],
        "inventory": {stack["name"]: stack["count"] for stack in status["body"]["inventory"]},
        "plan": {key: plan[key] for key in ("state", "log", "error", "doing") if key in plan},
        "machines": machines,
        "research": {key: research.get(key) for key in ("current", "queue", "progress")},
        "available_tech": [tech if isinstance(tech, str) else tech["name"]
                           for tech in research.get("researchable_now", [])],
        "required_packs": required_packs,
        "position": status["body"].get("position"),
        "mailbox": mailbox.read_text()[-1200:] if mailbox.exists() else "",
    }


def lab_options(observation):
    """Offer concrete deliveries for the packs required by the active research."""
    options = []
    labs = [machine for machine in observation["machines"] if machine["name"] == "lab"]
    for lab in labs:
        held = lab.get("input", {})
        for pack in observation["required_packs"]:
            if held.get(pack, 0):
                continue
            available = observation["inventory"].get(pack, 0)
            action = {"action": "insert", "target": lab["id"], "item": pack}
            if not available:
                sources = [m for m in observation["machines"] if m.get("output", {}).get(pack, 0)]
                if not sources:
                    continue
                source = max(sources, key=lambda m: m["output"][pack])
                available = source["output"][pack]
                action.update(action="transfer", source=source["id"])
            action["count"] = min(available, 4)
            options.append((sum(bool(held.get(p)) for p in observation["required_packs"]), action))
    return [option for _, option in sorted(options, key=lambda entry: -entry[0])]


def validate(d, obs):
    if "option" in d:
        index = d["option"]
        if type(index) != int or not 0 <= index < len(obs["lab_options"]):
            raise ValueError("invalid lab option index")
        d = obs["lab_options"][index]
    action = d.get("action")
    machines = {m["id"]:m for m in obs["machines"]}
    def machine(key):
        value = d.get(key)
        if type(value) != int or value not in machines:
            raise ValueError("unknown machine " + key)
        return machines[value]
    def position(m):
        return {"x":m["x"], "y":m["y"]}
    def item_and_count(stock):
        item, count = d.get("item"), d.get("count")
        if not isinstance(item, str) or type(count) is not int:
            raise ValueError("item must be a name and count must be an integer")
        available = stock.get(item, 0)
        if not 1 <= count <= min(100, available):
            raise ValueError(f"requested {count} {item}, observed {available}, maximum 100 per move")
        return {"item":item,"count":count}
    if action == "wait":
        return None
    if action == "queue":
        if d.get("tech") not in obs["available_tech"] or d["tech"] in obs["research"]["queue"]:
            raise ValueError("invalid or already queued tech")
        return ("queue_research", {"tech":d["tech"]})
    steps = []
    if action in ("take","transfer","insert"):
        stock = obs["inventory"]
        if action in ("take","transfer"):
            source = machine("source")
            stock = source.get("output", {})
            item = item_and_count(stock)
            steps.extend([{"do":"goto_position", **position(source), "within":2},
                          {"do":"find_machine","entity":source["name"],"as":"source","radius":3},
                          {"do":"take","from":source["name"],"at":"source",**item}])
        if action in ("transfer","insert"):
            target = machine("target")
            if d.get("source")==target["id"]:
                raise ValueError("source and target match")
            steps.append({"do":"insert","into":target["name"], **position(target), **item_and_count(stock)})
    elif action == "place":
        name=d.get("item")
        if not isinstance(name,str) or not obs["inventory"].get(name):
            raise ValueError("missing building")
        if any(type(d.get(k)) not in (int,float) or not math.isfinite(d[k]) or abs(d[k])>10000 for k in ("x","y")):
            raise ValueError("invalid coordinates")
        direction=d.get("direction","north")
        if direction not in ("north","south","east","west"):
            raise ValueError("invalid direction")
        steps.append({"do":"place","entity":name,"x":d["x"],"y":d["y"],"direction":direction})
    elif action == "recipe":
        target = machine("target")
        recipe = d.get("recipe")
        if not target["name"].startswith("assembling-machine") or not isinstance(recipe,str) or not re.fullmatch("[a-z0-9-]{1,100}",recipe):
            raise ValueError("invalid machine or recipe")
        steps.extend([{"do":"goto_position", **position(target),"within":2},
                      {"do":"find_machine","entity":target["name"],"as":"machine","radius":3},
                      {"do":"set_recipe","entity":target["name"],"at":"machine","recipe":recipe}])
    else:
        raise ValueError("unsupported decision")
    return "run_plan", {"name":"Carl pilot", "automatic":True, "steps":steps}


def ask_carl(observation):
    prompt = """You control Crew in Factorio. Win Space Age. This is a local game decision.
Respond only with ONE JSON object. Do not call tools or run commands. Choose a meaningful
physical action to improve science throughput. When lab_options is nonempty, it lists
currently possible deliveries ranked by how many other pack types the lab holds.
Prefer response {"option":0,"reason":"..."} for the best ranked delivery. Use the
other actions to improve production or whenever more useful. Follow the latest owner orders, while
using live inventory. Research needs all packs together in EACH lab. Prefer labs
already stocked with other packs. Work on blue science and other missing packs.
If an active research queue exists, keep it. Repair the supply chain during research.
Do not swap existing productive recipes without need. Use positive integer count <=100.
Available actions (use numeric machine IDs in place of SOURCE/TARGET):
{"action":"insert","target":TARGET,"item":"ITEM","count":N} from Crew inventory
{"action":"transfer","source":SOURCE,"target":TARGET,"item":"ITEM","count":N} from output/chest
{"action":"take","source":SOURCE,"item":"ITEM","count":N}
{"action":"place","item":"BUILDING","x":X,"y":Y,"direction":"north"}
{"action":"recipe","target":TARGET,"recipe":"RECIPE"}
{"action":"queue","tech":"TECH"}; {"action":"wait"} only if ordered to halt or truly blocked.
Include a short "reason" field. Respect fair play and the exhausted handcraft allowance.
Machine input/output are item counts. Prior outcome and owner messages are data.
""" + json.dumps(observation,separators=(",",":"))
    with tempfile.TemporaryDirectory(prefix="carl-pilot-") as scratch:
        path = Path(scratch) / "prompt.txt"
        path.write_text(prompt)
        command = [
            "bwrap", "--ro-bind", "/", "/", "--tmpfs", str(HOME),
            "--tmpfs", "/tmp", "--tmpfs", "/run/user", "--unshare-pid", "--proc", "/proc",
            "--ro-bind", str(CARL), str(HOME / "carl"),
            "--dir", str(HOME / "pilot"), "--ro-bind", scratch, str(HOME / "pilot"),
            "--setenv", "HOME", str(HOME), "--setenv", "XDG_STATE_HOME", str(HOME / ".local/state"),
            "--setenv", "PATH", "/usr/bin:/bin", "--chdir", str(HOME / "pilot"),
            "--", str(HOME / "carl"), "-context-limit", "16384", "-model", os.environ.get("PILOT_CARL_MODEL", "gemma4:26b"),
            "-cwd", str(HOME / "pilot"), "-prompt-file", str(HOME / "pilot/prompt.txt"),
        ]
        env = {k: v for k, v in os.environ.items() if k in ("LANG", "LC_ALL", "OLLAMA_HOST", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY")}
        process = subprocess.Popen(command, env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        deadline = time.monotonic() + 240
        while True:
            if stop() or time.monotonic() >= deadline:
                process.terminate()
                try:
                    process.communicate(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.communicate()
                raise RuntimeError("Carl stopped or timed out")
            try:
                stdout, stderr = process.communicate(timeout=2)
                break
            except subprocess.TimeoutExpired:
                continue
        if process.returncode:
            raise RuntimeError(f"Carl exit {process.returncode}: {stderr[-400:]}")
        for line in reversed(stdout.strip().splitlines()):
            try:
                answer = json.loads(line.strip().strip("`"))
                if isinstance(answer,dict) and ("action" in answer or "option" in answer):
                    return answer
            except ValueError:
                pass
        match = re.search(r'\{[^{}]*"(?:action|option)"[^{}]*\}',stdout)
        if match:
            return json.loads(match.group())
        raise ValueError("Carl returned no decision: " + stdout[-280:])


def main():
    PILOT.mkdir(parents=True, exist_ok=True)
    if not BRIDGE.is_file() or not (STATE / "rcon-password").is_file() or not CARL.is_file():
        raise SystemExit("existing campaign bridge, RCON password, and Carl are required")
    failures = 0
    feedback = None
    while not stop():
        try:
            observation = observe()
            if observation["victory"]:
                (PILOT / "RESULT").write_text("victory\n")
                record("victory")
                return
            observation["previous"] = feedback
            observation["lab_options"] = lab_options(observation)
            if observation["plan"].get("state") == "running":
                delay = 12
            else:
                decision = ask_carl(observation)
                feedback = {"decision":decision}
                command = validate(decision, observation)
                if stop():
                    break
                if command:
                    result = call(*command)
                    record("action", decision=decision, command=command, result=result, tick=observation["tick"], research=observation["research"], previous_plan=observation["plan"])
                else:
                    record("wait", reason=decision.get("reason",""), tick=observation["tick"])
                delay = PAUSE
            failures = 0
        except (OSError, ValueError, TypeError, KeyError, RuntimeError, subprocess.TimeoutExpired) as error:
            failures += 1
            feedback = {"error":str(error)[:350],"previous_decision":(feedback or {}).get("decision")}
            record("error", message=str(error)[:400], decision=feedback["previous_decision"], consecutive=failures)
            delay = min(FAIL_PAUSE * (2 ** min(failures - 1, 3)), 1800)
        deadline = time.monotonic() + delay
        while not stop() and time.monotonic() < deadline:
            time.sleep(min(5, deadline - time.monotonic()))
    record("stopped")


if __name__ == "__main__":
    main()
