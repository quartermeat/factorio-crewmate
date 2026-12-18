# Space Age campaign · 2026-12-17

Jeremy now joins the dedicated server from regular Factorio. On the same PC use Multiplayer → Connect to address → `127.0.0.1:34198`. Leave the player slot free for him. Keep the server and all three pilots running even when nobody is connected. Never stop Jeremy's own Factorio process.

The older managed viewer and fullscreen switch share the same Steam identity. Keep the managed clients off during direct play. The world and restart scripts normally refresh the viewer. When handing back to direct play, verify the restart, then release just the managed client, camera overlay, desktop viewer and viewer monitor. Leave the private display stack available.

## Current campaign

Jeremy is demonstrating a fresh Space Age opening. The active pilots run from the main checkout. The detached factorio-live checkout supplies the mod to both clients and the server. Keep them on the same version. The older bootstrap in campaign-runtime.md creates a different world.

Mate switched to the Codex run-mate controller after Claude reached its weekly limit. Keep one controller per body. Check the timestamp of actual Mate actions in ~/.local/state/factorio-pilot/actions.jsonl and inspect the latest sessions/mate-*.jsonl for errors if they stop. A running service can be sleeping between failed sessions. Check carl-events.jsonl and guard-events.jsonl for Crew and Guard.

## Learning the build order

Jeremy leads placement. Support his opening with materials, fuel and missing production. When he leaves, keep building toward Space Age victory. Do not import orders, craft balances or coordinates from a previous world.

At pickup, the Codex EPM reads the following local records.

- `~/.local/share/crewmate-campaign/data/script-output/crewmate/build-plan.md` groups Jeremy's consecutive actions in order. Match the map seed before using earlier entries.
- `lessons.jsonl` in the same directory records individual actions. Use the tick, surface, orientation and coordinates to distinguish the layout he kept from temporary placements.
- `~/.local/state/factorio-pilot/build-lessons.md` holds Mate's interpretation. Check it against recorded actions, current output and the mailbox before turning a pattern into a new order.

For each stage, write down what triggered the build, what went in, the arrangement relative to resources or the previous stage, what came out and what signalled readiness to expand. Attribute agent work separately. Treat inferred reasons as hypotheses. Ask Jeremy about intent only when the answer changes the plan. Carry the design forward through these notes and the pilot brief.

## Previous world only · December 9 seed

Open the oil field near (190, -380) for chemical science. Mate reported clearing the approach at (150, -290) and the spawners near (-100, -11). Scout again before advancing. Guard handles routine turret reloads. Preserve the handcraft limits in the pilot shims.

Check the recipes and stock before each move. Supply iron plates to firearm magazine assembler 1489. Feed its output, steel and copper to piercing magazine assembler 1482. Stage ammunition and turrets before the next push. Record progress in the campaign mailbox. Only a confirmed game victory counts as completion.

At tick 41727525 Crew delivered 100 iron plates to 1489 through its normal plan interface. The inserter at (-2.5, -16.5) feeds 1482 automatically. Chest 1497 received piercing rounds. Mate counted four spawners and a worm at the oil field. Guard now sees loaded turrets separately from stock. On a missing model decision Crew can feed an existing powered magazine assembler when ammunition runs out and a turret is low.

## Optional managed viewer operations

Both scripts/pilot.sh world and restart refresh the private client, desktop viewer and camera control. For the running campaign, scripts/pilot.sh watch starts the transient user monitor without cycling the game. Check systemctl --user status factorio-watch-monitor factorio-watch-local and carl desktop. The private display stack and factorio-live-view helper must already be installed. The monitor watches the private client PID, not the headless server. It cannot repair a failed private display or reconnect a disconnected client on its own.

The monitor checks every ten seconds. It replaces a missing viewer and refreshes a minimized managed viewer on the current workspace. When Kröhnkite expands a sibling tile after the viewer closes, it can retile seven windows plus the viewer. At eight occupied windows it waits. The tiler selects the final cell.

Live checks covered viewer replacement and minimization. The game stayed up throughout. The restart hook and PID changes were tested in isolation. Go tests, shell syntax and 26 Python tests passed separately.

## Player controls · v0.52.0

See [Playing and spectating](camera.md). Keep the private display view-only with loopback binding, authentication and clipboard restrictions. Only the local fullscreen client accepts gameplay input. Both clients use the same player in turn. Leave the server, the private display stack and the three pilots running during client changes.

The dedicated server runs with `auto_pause=false`. Keep that setting so Crew, Mate and Guard can progress without a human connected. The native client runs under `factorio-play.service`. Check `~/.local/state/factorio-pilot/bin/factorio-play status` for the native PID, 0 for observer mode or -1 during a transition. Its stop hook relaunches the private client and monitor. Inspect `~/.local/state/factorio-view/native/factorio-current.log` for graphics settings and multiplayer join status. Use the overlay to switch modes so the camera follows the selected agent on return.

## Carl worker entry point

The Crew and Guard pilot controllers pass `-worker` to Carl for each unattended model decision. Both retain their Bubblewrap sandbox, explicit model and context, and JSON decision format. Deploy this caller change together with the Carl release supporting the worker flag.

## First spawn fix · v0.51.2

The original Spawn & Play stopped following and moved the spectator to spawn without attaching a character. The corrected command creates a character at a clear location near the Nauvis spawn, checks for hostiles within 48 tiles and explicitly attaches the player. It refuses a second body or a pending respawn. If attachment fails it removes the unused new body and attempts to restore the previous camera.

The live button attached quartermeat at (0, 0) with 250 HP and enabled viewer input. Four characters were present, including the three agents. Use Spectate and Play for subsequent transitions.

The live Play test joined the existing campaign at 3440×1440 on the RTX 3090 Ti using the very-high preset and PipeWire stereo. With zero players connected, the world advanced from tick 41851320 to 41851867 in nine seconds. All three pilot services stayed active. Spectate appeared at the top center. The player took over, so the return path was tested only in automated checks.

## Seed 1816403792 · local player

The first client joined with an empty name. The owner resolver recognizes that blank first player only on this seed while the named account is absent. It leaves Steam settings untouched. Check the connected player and owner attribution before relying on recorded placements.

## Work chat and tool animations · v0.54.0

Crew, Guard and Mate report plan steps to in-game chat, including automatic plans. A joining player gets a recap of running plans. Repeated identical work messages are suppressed for ten seconds. Restart the Carl pilot services after deploying the matching mod to enable non-plan notifications.

Player mining, chopping and construction use short, character-anchored tool overlays. Check the server log for `crewmate actions` on rendering errors. [Player controls and chat](camera.md) covers the interaction. The original map and pilot history from the December 9 run are archived in `~/.local/share/factorio-campaign-backups/2026-12-09-182658-2478311414/1797557686817948105/`.
