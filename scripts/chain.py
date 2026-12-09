#!/usr/bin/env python3
"""Read-only supply-chain planner: how to get COUNT of ITEM without hand-crafting.

Usage: chain.py BODY ITEM [COUNT]

Walks the recipe tree from ITEM down to raw resources. For every node it reports
stock already on hand (the body's pockets, chests and machine outputs), machines
already set to that recipe, and otherwise the assembler or furnace that must be set
up. Free assemblers (placed, no recipe) are listed so a plan can claim them. The
probe only prints game state; it changes nothing.
"""

import json
import math
import os
from pathlib import Path
import subprocess
import sys

import pilot_carl

RAW = {"iron-ore", "copper-ore", "coal", "stone", "wood", "uranium-ore", "crude-oil", "water",
       "petroleum-gas", "light-oil", "heavy-oil", "sulfuric-acid", "lubricant", "steam"}

RECIPES = """local want={} for w in string.gmatch(%s,"[^,]+") do want[#want+1]=w end
 local out,seen={},{} local f=game.forces.player
 local function recipe_for(item) local r=prototypes.recipe[item] if r and not r.hidden then return r end
  for _,x in pairs(prototypes.get_recipe_filtered{{filter="has-product-item",elem_filters={{filter="name",name=item}}}}) do
   if not x.hidden and not string.find(x.name,"recycling") then return x end end end
 local function walk(item,depth) if seen[item] or depth>8 then return end seen[item]=true
  local r=recipe_for(item) if not r then out[item]={raw=true} return end
  local cat="crafting" local ok,c=pcall(function() return r.category end) if ok and c then cat=c else
  local ok2,cs=pcall(function() return r.categories end) if ok2 and cs then for k,v in pairs(cs) do cat=type(k)=="string" and k or v break end end end
  local node={recipe=r.name,category=cat,enabled=f.recipes[r.name] and f.recipes[r.name].enabled or false,ingredients={},yield=1}
  for _,p in pairs(r.products) do if p.name==item then node.yield=p.amount or p.amount_max or 1 end end
  for _,g in pairs(r.ingredients) do node.ingredients[#node.ingredients+1]={name=g.name,amount=g.amount,fluid=g.type=="fluid"}
   if g.type=="item" then walk(g.name,depth+1) end end
  out[item]=node end
 for _,w in pairs(want) do walk(w,0) end rcon.print(helpers.table_to_json(out))"""

FREE = """local a={} for _,e in pairs(game.surfaces[1].find_entities_filtered{force=game.forces.player,type="assembling-machine"}) do
 if not e.get_recipe() then a[#a+1]={id=e.unit_number,name=e.name,x=e.position.x,y=e.position.y,
 unpowered=(e.status==defines.entity_status.no_power) or nil} end end rcon.print(helpers.table_to_json(a))"""


def bridge(body, args):
    env = os.environ.copy()
    env["CREWMATE_RCON_PASSWORD"] = (pilot_carl.STATE / "rcon-password").read_text().strip()
    result = subprocess.run([str(pilot_carl.BRIDGE), "-rcon", pilot_carl.RCON, "-body", body, *args],
                            env=env, text=True, capture_output=True, timeout=20)
    if result.returncode:
        raise RuntimeError(result.stderr.strip()[:300] or "bridge failed")
    return result.stdout.strip()


def lua(body, script):
    raw = bridge(body, ["exec", "/sc " + " ".join(script.splitlines())])
    try:
        return json.loads(raw)
    except ValueError:
        raise RuntimeError("probe failed: " + raw[:300])


def plan(item, count, recipes, machines, pockets, free):
    lines, used_free, steps = [], [], []
    held, left = {}, {}
    for m in machines:
        for name, n in (m.get("output") or {}).items():
            held.setdefault(name, []).append((n, f"u{m['id']} {m['name']} ({m['x']},{m['y']})"))

    def walk(name, need, depth):
        pad = "  " * depth
        pocket = pockets.get(name, 0)
        sources = [f"pocket {pocket}"] if pocket else []
        for n, where in sorted(held.get(name, []), reverse=True)[:3]:
            sources.append(f"{where} {n}")
        if name not in left:  # stock is shared by every branch that needs it
            left[name] = pocket + sum(n for n, _ in held.get(name, []))
        have = min(left[name], need)
        left[name] -= have
        net = need - have
        node = recipes.get(name, {"raw": True})
        stock = f" stock: {'; '.join(sources)}." if sources else " stock: none."
        if node.get("raw") or name in RAW:
            lines.append(f"{pad}{name} x{need} RAW.{stock}" + (f" MINE {net} more." if net else " Enough."))
            if net:
                steps.append(f"mine or belt {net} {name}")
            return
        makers = [m for m in machines if m.get("recipe") == node["recipe"]]
        smelt = node["category"] == "smelting"
        if smelt:
            makers = [m for m in machines if m["name"].endswith("furnace") and name in (m.get("output") or {})] or makers
        head = f"{pad}{name} x{need} via {node['recipe']} ({node['category']}{'' if node['enabled'] else ', NOT UNLOCKED'}).{stock}"
        if not net:
            lines.append(head + " Enough: take it.")
            steps.append(f"take {need} {name} from {sources[0] if sources else 'stock'}")
            return
        if makers:
            m = makers[0]
            head += f" Made by u{m['id']} ({m['x']},{m['y']})" + (" UNPOWERED" if m.get("unpowered") else "") + "."
            steps.append(f"feed u{m['id']} for {net} {name}")
        elif smelt:
            head += " Needs a fuelled furnace on this ore."
            steps.append(f"smelt {net} {name} in a furnace")
        else:
            spare = next((f for f in free if f["id"] not in used_free and not f.get("unpowered")), None)
            if spare:
                used_free.append(spare["id"])
                head += f" SET free assembler u{spare['id']} ({spare['x']},{spare['y']}) to {node['recipe']}."
                steps.append(f"set u{spare['id']} to {node['recipe']} and feed it for {net} {name}")
            else:
                head += " No free powered assembler: place one from stock (assembling-machine-* in a chest) on power."
                steps.append(f"place an assembler on power, set it to {node['recipe']}, feed it for {net} {name}")
        if not node["enabled"]:
            head += " Research must unlock it first."
        lines.append(head)
        batches = math.ceil(net / node.get("yield", 1))
        for g in node["ingredients"]:
            if g["fluid"]:
                lines.append(f"{pad}  {g['name']} {g['amount'] * batches} (fluid): pipe it in from an existing line.")
                continue
            walk(g["name"], g["amount"] * batches, depth + 1)

    walk(item, count, 0)
    steps.reverse()  # leaves first: raw and intermediates before the final assembler
    return lines, steps


def main(argv):
    if len(argv) < 3:
        print(__doc__.strip().splitlines()[2])
        return 2
    body, item = argv[1], argv[2]
    count = int(argv[3]) if len(argv) > 3 else 1
    recipes = lua(body, RECIPES % json.dumps(item))
    machines = lua(body, pilot_carl.MACHINES)
    free = lua(body, FREE)
    free = free if isinstance(free, list) else []
    status = json.loads(bridge(body, ["call", "status", "{}"]))
    pockets = {s["name"]: s["count"] for s in status["body"]["inventory"]}
    lines, steps = plan(item, count, recipes, machines, pockets, free)
    print(f"CHAIN for {count} {item} (no hand-crafting):")
    print("\n".join(lines))
    print("STEPS, leaves first:")
    for n, step in enumerate(dict.fromkeys(steps), 1):
        print(f"{n}. {step}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
