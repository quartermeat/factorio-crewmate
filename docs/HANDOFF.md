# Space Age campaign · 2026-12-17

Keep the desktop viewer visible whenever the campaign runs. Restart it after every game restart. Use the private display and one free desktop cell. Leave unrelated windows alone.

## Current campaign

Use the existing world. The active pilots run from the main checkout. The detached factorio-live checkout holds the mod at v0.50.1. The subsequent pilot fixes require no mod reload. The older bootstrap in campaign-runtime.md creates a different world.

Mate switched to the Codex run-mate controller after Claude reached its weekly limit. Keep one controller per body. Check the timestamp of actual Mate actions in ~/.local/state/factorio-pilot/actions.jsonl and inspect the latest sessions/mate-*.jsonl for errors if they stop. A running service can be sleeping between failed sessions. Check carl-events.jsonl and guard-events.jsonl for Crew and Guard.

## Next objective

Open the oil field near (190, -380) for chemical science. Mate reported clearing the approach at (150, -290) and the spawners near (-100, -11). Scout again before advancing. Guard handles routine turret reloads. Preserve the handcraft limits in the pilot shims.

Check the recipes and stock before each move. Supply iron plates to firearm magazine assembler 1489. Feed its output, steel and copper to piercing magazine assembler 1482. Stage ammunition and turrets before the next push. Record progress in the campaign mailbox. Only a confirmed game victory counts as completion.

At tick 41727525 Crew delivered 100 iron plates to 1489 through its normal plan interface. The inserter at (-2.5, -16.5) feeds 1482 automatically. Chest 1497 received piercing rounds. Mate counted four spawners and a worm at the oil field. Guard now sees loaded turrets separately from stock. On a missing model decision Crew can feed an existing powered magazine assembler when ammunition runs out and a turret is low.

## Viewer operations

Both scripts/pilot.sh world and restart refresh the private client, desktop viewer and camera control. For the running campaign, scripts/pilot.sh watch starts the transient user monitor without cycling the game. Check systemctl --user status factorio-watch-monitor factorio-watch-local and carl desktop. The private display stack and factorio-live-view helper must already be installed. The monitor watches the private client PID, not the headless server. It cannot repair a failed private display or reconnect a disconnected client on its own.

The monitor checks every ten seconds. It replaces a missing viewer and refreshes a minimized managed viewer on the current workspace. When Kröhnkite expands a sibling tile after the viewer closes, it can retile seven windows plus the viewer. At eight occupied windows it waits. The tiler selects the final cell.

Live checks covered viewer replacement and minimization. The game stayed up throughout. The restart hook and PID changes were tested in isolation. Go tests, shell syntax and 26 Python tests passed separately.

## Player controls · v0.51.0

See [Playing and spectating](camera.md). The viewer now accepts local input while the private x11vnc server gates it. Keep the server's view-only startup, loopback binding, authentication and clipboard restrictions. The controls start locked. After a viewer replacement, use Play again to resume control. The camera service runs its lock command on exit.

The live spectator had no associated character. All three characters belonged to the pilots. Spawn & Play requires an explicit click. No character was created during deployment. Live checks covered the spawn preconditions and pointer blocking, passing and blocking again. The character transitions were tested with mocks.

## Carl worker entry point

The Crew and Guard pilot controllers pass `-worker` to Carl for each unattended model decision. Both retain their Bubblewrap sandbox, explicit model and context, and JSON decision format. Deploy this caller change together with the Carl release supporting the worker flag.

## First spawn fix · v0.51.2

The original Spawn & Play stopped following and moved the spectator to spawn without attaching a character. The corrected command creates a character at a clear location near the Nauvis spawn, checks for hostiles within 48 tiles and explicitly attaches the player. It refuses a second body or a pending respawn. If attachment fails it removes the unused new body and attempts to restore the previous camera.

The live button attached quartermeat at (0, 0) with 250 HP and enabled viewer input. Four characters were present, including the three agents. Use Spectate and Play for subsequent transitions.
