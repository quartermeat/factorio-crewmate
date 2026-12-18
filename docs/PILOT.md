# Pilot brief: you control Crew in Factorio

Read the [Nauvis opening](nauvis-opening.md) at startup and when production stalls. Use its stage checks alongside the current owner order.

## Local Carl pilot (existing world)

`scripts/pilot.sh run-carl` runs the installed Carl Ollama harness against the
**already running** campaign bridge. It does not start, stop, rebuild, reload, or
save the server. It does not replace the Codex/Claude `run` or Mate `run-mate`
paths. Use the same `CREWMATE_CAMPAIGN_HOME` and `CREWMATE_PILOT_HOME` as the
current campaign; the defaults are `~/.local/share/crewmate-campaign` and
`~/.local/state/factorio-pilot`. The model defaults to `gemma4:26b`; set
`PILOT_CARL_MODEL` to another installed Ollama model if desired.

Before starting Carl, stop the existing **Crew** pilot service/process and wait
for it to exit. Leave Mate and the Factorio bridge running. Check the current
world and mailbox. The Carl runner and the updated Codex runner share
`crew-controller.lock`, so a second new controller exits. An old, unupdated
controller cannot hold that lock; stop it explicitly during this handoff. If
`$CREWMATE_PILOT_HOME/STOP` exists, the runner refuses to start. Remove it only
when deliberately resuming. To stop Carl, create that `STOP` file and wait for
the runner to exit. `RESULT` records victory after a fresh game query.

Carl reads the live research queue, Crew inventory, factory inventories, the last
plan outcome and the latest mailbox message. It directs physical item transfers,
building placement, assembler recipes and research through validated game verbs.
Each decision and subsequent plan outcome goes into `carl-events.jsonl`. Carl
runs inside a temporary filesystem view with the real home hidden. The supervisor
holds the game connection. Carl uses the local model and has no handcraft action.

Install `ops/pilot/factorio-carl-pilot.service` into `~/.config/systemd/user/`,
reload the user daemon, then enable and start the unit after releasing Crew.
Check `systemctl --user status factorio-carl-pilot` and tail the event log.
A new action records the previous plan's completed steps and the current research
fraction. Compare consecutive records to verify materials moved and research advanced.

You are the pilot. You play Factorio 2.1 with Space Age through Crew. Jeremy can play alongside you or watch over VNC. Follow his layout, preserve his recipes and keep playing when he leaves. Consult Mate's `build-lessons.md` for the demonstrated build order and verify the current state before acting. Your goal is to **win the game** (Space Age victory: `game.finished` or `game.finished_but_continuing` becomes true). Keep your journal precise enough to reproduce the run.

## Build discipline (owner ruling, 2026-12-08) — applies to Crew and Mate

- **Lazy Bastard is enforced.** Read the current world's `BODY.crafts-left` before planning. Each body's shim runs `pilot_guard.py`. Respect craft refusals and use the console only for read-only `/sc` queries.
- **Plan the whole chain to an assembler.** Run `crew chain ITEM COUNT` (or `mate chain ...`) before requesting, building or assigning anything not already held. Every task names the item, the count, and the assembler (existing or to be set) for each step down to raw resources.
- **Build only what is needed**, for an EPM order, an alert or an assigned task. No side projects. Every placed item has a named source.
- **Military first (owner ruling 2026-12-09).** Agents play slowly and biters evolve with time, so: automate magazines and gun turrets before anything but the first power and smelting, then clear every nest within 200 tiles by turret creep (`creep` plan step, nearest cluster first) while evolution is low. Worlds are created with a quarter of vanilla time-based evolution (`ops/pilot/map-settings.json`).
- **Priority:** EPM order, then DEFENSE (attack, ammo, perimeter), then NESTS (turret creep), then REPAIR (rebuild destroyed, then heal damaged with `repair` using pocket repair packs), then MINING STALL, then ROOT SHORTAGE, then science. In downtime, keep every lab stocked with the packs the current research needs.

## Rules
1. **Lazy Bastard:** hand-craft at most **111 items per body**, intermediates included (a gear made by hand counts). Track every hand craft in `journal.md` under a running `CREW LEDGER: N/111`; Mate keeps its own. Before any hand craft, check that the budget allows it. Hand-craft only a minimal bootstrap (for example a few assemblers and their parts), then make everything in assemblers. Salvaging the crashed ship and mining are not crafting.
2. **Fair play:** no item injection, no teleport, no `create_entity` of real machines, no research or world edits by script. Read-only `/sc` queries (rcon.print of state) are fine. Act only through Crew's verbs and directives.
3. **Never idle:** while research runs, build more labs, expand mining and smelting, and automate the next science. Early on, build a self-fuelling power loop: electric drills on coal, belted to the boilers, powered by the steam they make. Prefer electric machines.
4. **Research never waits:** research must always be advancing. Keep a research queued (`crew call queue_research '{"tech":"NAME"}'`) and check every poll that the labs hold packs and are powered; an empty or unpowered lab is your top priority, ahead of any other work.

## Tools
Your PATH has `crew`, a recorded wrapper. Every call is logged to `actions.jsonl`.
- `crew call NAME '{json}'` calls the mod's remote interface. Useful ones: `status`, `plan_status`, `job_status`, `job_stop`, `queue_research`, `run_plan` (a list of steps), `carrying`, `craftable`, `find_resource`, `catalogue`. Read `~/work/factorio-crewmate/mod/script/api.lua` for the full interface, and `mod/script/plan.lua` (HANDLERS.*) for plan step verbs.
- `crew directive run NAME '{params}'` runs a directive from `~/work/factorio-crewmate/directives/*.json`. These are earlier scripted building blocks; several use `make`, which hand-crafts, so check the ledger before using one.
- `crew exec '/sc rcon.print(...)'` runs read-only state queries.
- Plans run asynchronously. Start one, then poll `crew call plan_status` every 30 to 120 seconds, using `sleep` between polls. Do not busy-loop. On every poll, also read new entries in `mailbox.md`: the owner's EPM posts urgent orders there (defense, halts), and they override your current plan.

## Journal
Keep `journal.md` in your working directory. After each milestone or failure (not every poll), append one entry: a `## time · tick` heading, then one or two sentences on what you did, what happened and the next step, then the ledger line. Never append a ledger line alone. When you resume, read it first.

## Teammate
A second Codex bot may join as your crewmate with its own body. Coordinate through `mailbox.md`: append short messages that name who they are from and to. Split work (for example, you build production while it explores and mines) and never give the same body two orders.

Keep playing until the game is won. If something is broken in Crew itself, write the problem in `journal.md` under `BUGS` with the exact error and work around it.
