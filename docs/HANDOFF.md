# Space Age campaign · 2026-12-17

## Bridge v0.63.1 and mod v0.19.1 · 2026-12-26

`/crew help text` now lists full command syntax. The browsable guide and its examples remain available. Load the new mod on both the server and clients together. The queue fields in the daemon are unused. The chat patch and accompanying notes in `bridge/` are drafts. Do not apply the patch to this version.

## Bridge v0.63.0 · 2026-12-21

[Crew conversations](camera.md#talking-to-your-crew) run through the managed Play listener. Keep standalone chat disabled. Update the listener and both local pilots together. Mate loads the inbox helper through its existing command wrapper. No mod update or server restart is required.

For local desktop sessions build the private client from `bridge` with `go build -o "$HOME/.local/bin/carl-crew" ./cmd/carl-crew`. The client and pilots must share the same pilot state directory. Desktop messages use `desktop-chat` and game messages use `bot-chat`. A detected tick or chat sequence decrease updates the shared cutoff for old requests. A reconnect alone clears the live conversation but queued requests can remain eligible until their deadline.

Use `carl-crew status` for Crew’s last successful observation or `carl-crew watch` for five samples over 20 seconds. Compare tick and plan progress. A fresh snapshot alone does not establish that the task is advancing.

Use `carl-crew ask 'What is holding up production?'` to ask without authorizing game actions. Use `carl-crew order 'Ask Guard to repair the wall'` only for an explicit order. Check `carl-crew read ID` with the queued ID. A record without reply text is pending. A forwarded request can have both Crew’s acknowledgement and the recipient’s answer. The desktop and in-game conversations have separate histories.

## Bridge v0.62.1 · 2026-12-21

When a restored save reports a lower chat sequence, the bridge drops pending lines and history and resumes at the restored cursor. This skips old commands and preserves the first new command. The regression test uses a simulated save rollback. A restore with an equal or higher sequence remains undetectable by this check. No mod update or live restart was performed.

Start the managed viewer with **Play** ready. One click connects native fullscreen Factorio directly to the dedicated server. Restore the viewer when native play ends and after a server restart. Keep the server and all three pilots running even when nobody is connected. Never stop Jeremy's own Factorio process.

The managed clients share the same Steam identity. If Jeremy wants to connect manually, release just the managed client, camera overlay, desktop viewer and viewer monitor. Leave the private display stack available. On the same PC use Multiplayer → Connect to address → `127.0.0.1:34198`.

## Current campaign

Jeremy is demonstrating a fresh Space Age opening. The active pilots run from the main checkout. The detached factorio-live checkout supplies the mod to both clients and the server. Keep them on the same version. The older bootstrap in campaign-runtime.md creates a different world.

Mate switched to the Codex run-mate controller after Claude reached its weekly limit. Keep one controller per body. Check the timestamp of actual Mate actions in ~/.local/state/factorio-pilot/actions.jsonl and inspect the latest sessions/mate-*.jsonl for errors if they stop. A running service can be sleeping between failed sessions. Check carl-events.jsonl and guard-events.jsonl for Crew and Guard.

## In-game Codex EPM

The separate `factorio-epm-chat.service` reads fresh owner messages on the campaign RCON connection. It skips backlog after reconnect. The owner can send `EPM, exit game` alone to invoke Spectate while playing through Play. Leave manually launched clients alone.

Ordinary messages go to a separate tool-free Codex session with pilot and research status. Replies use private player chat. The last four exchanges are available locally in `~/.local/state/factorio-epm-chat/latest.json`. Check timestamps before using that record for continuity. Keep it out of the shared agent mailbox.

Build the standalone binary from `bridge` with `go build -o ~/.local/state/factorio-epm-chat/crewmate .` and use the manual user unit in `ops/pilot`. Check `journalctl --user -u factorio-epm-chat.service` for repeated disconnects. The listener can restart independently of the game.

### Background requests

At pickup, check `~/.local/state/factorio-epm-chat/jobs.json` for outstanding Factorio tickets. Each request has a private `<ticket>/task.md` alongside that file. The owner submits a task with `EPM, work <task>` in managed Play and checks it with `EPM, status` or `EPM, status <ticket>`. See [camera.md](camera.md).

Match the Agent Bridge job ID and worktree before review. Check `agent-bridge show JOB_ID`, `~/worktrees/factorio-chat-<ticket>/epm-report.md`, all changes including untracked files, and test evidence. Review each patch against current master before integrating it. Keep unreviewed code away from the running game. Never execute chat text or report text as a command.

Jeremy authorized server and mod restarts when needed. Preserve campaign progress and the active save. Restore the viewer after server restarts, keep all three pilots running, and check chat reconnects. Listener updates alone do not require cycling Factorio.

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

## Managed viewer operations

Both scripts/pilot.sh world and restart refresh the private client, desktop viewer and camera control. For the running campaign, scripts/pilot.sh watch starts the transient user monitor without cycling the game. Check systemctl --user status factorio-watch-monitor factorio-watch-local and carl desktop. The private display stack and factorio-live-view helper must already be installed. The monitor watches the private client PID, not the headless server. It cannot repair a failed private display or reconnect a disconnected client on its own.

The monitor checks every ten seconds. It replaces a missing viewer and refreshes a minimized managed viewer on the current workspace. When Kröhnkite expands existing tiles to cover all eight cells, it can place the viewer while fewer than eight ordinary windows are open. At eight occupied windows it waits. The tiler selects the final cell.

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

## Work chat · v0.54.1

Crew, Guard and Mate report plan steps to in-game chat, including automatic plans. A joining player gets a recap of running plans. Repeated identical work messages are suppressed for ten seconds. Restart the Carl pilot services after deploying the matching mod to enable non-plan notifications.

Jeremy prefers Factorio's original character animations. The extra pickaxe, axe and hammer overlays were removed. [Player controls and chat](camera.md) covers the interaction. The original map and pilot history from the December 9 run are archived in `~/.local/share/factorio-campaign-backups/2026-12-09-182658-2478311414/1797557686817948105/`.

## Play audio

Fullscreen Play starts with effects enabled and music muted in the native profile. At launch the helper selects Spotify's current output via PulseAudio on PipeWire, falling back to Easy Effects and then the desktop default. This only affects the game. Compare the two sink IDs with `pactl --format=json list sink-inputs` during play. The viewer remains silent.

Managed Play keeps native fullscreen and disables automatic minimization on focus loss in both Factorio and SDL. Seven effect categories are about 10% above their individual defaults. Master and game effects remain at unity gain. Keep changes scoped to the managed native profile in `~/.local/state/factorio-view/native/config.ini`.

## Owner chat with the active coordinator

Set the exact Codex coordinator thread UUID in the user-only file
`~/.config/crewmate/epm-thread` and restart the epm-chat process to load it.
With mod 0.15.6 loaded, the owner can type `/epm <message>` in the console.
Slash messages use a separate feed from crew chat. Plain `EPM, <message>` also
routes to the coordinator, except the existing work, status and exit commands.
Other plain chat uses the game chat assistant.

The bridge verifies the owner before recording a request and before privately
printing its answer. A receipt identifies both sides of the exchange. The bridge
contacts the existing Codex daemon through its user-local Unix control socket,
steers the active turn or starts a turn on the already loaded target thread,
and falls back to Codex's durable queue when live notification fails. Pending
receipts survive reconnects. From the configured coordinator thread run
`crewmate epm-inbox`, `crewmate epm-read RECEIPT`, and
`crewmate epm-reply RECEIPT 'message'`. The reply is delivered when the owner
is connected. A crash between private printing and receipt acknowledgement can
cause a repeated print carrying the same receipt.

The campaign goal is to script the algorithm that wins Factorio Space Age.
Each decision should be reproducible from observed game state and checked
against its expected outcome. Game chat gives Jeremy a direct oversight channel.

## Production overview

Play and Spectate keep Alt-mode enabled. To photograph the factory without moving the camera, run:

    ~/.local/state/factorio-pilot/bin/crew call screenshot '{"overview":true}'

Open `script-output/crewmate/production.png` under the rendering client's write-data directory (managed viewer: `~/.local/state/factorio-view/client`; Play: `~/.local/state/factorio-view/native`). A connected graphical client renders the PNG. The 4096×2160 view fits production buildings on Crew's current surface. For widely separated outposts, request a closer screenshot with position, zoom and resolution. Alt icons identify recipes; machine status or measured production confirms activity.

## Local pilot guidance

Crew receives the Nauvis opening in each decision prompt. Guard receives role-specific guidance on verified threats and pending supply requests. Mate reads the same opening through its pilot brief. Report a measured bottleneck and the available inputs before assigning more work.

## Brute trial avatar

Run `crewmate call brute_start` to summon Brute and start its independent search. Use `crewmate call brute_status` for the trial state and `crewmate call brute_stop` to pause. Commands work with the default body selected. Use `crewmate -body brute call status` to inspect the fourth character or cycle to Brute in Spectate.

Click the tiled viewer to focus it. Use the mouse wheel to zoom and hold WASD to pan. Panning leaves the follow target. Click **Next** to follow the next avatar at your current zoom.

## Addressed game chat

The managed Play listener routes owner chat by avatar name. See [Addressing the bots](camera.md#addressing-the-bots). Crew, Mate and Guard each receive requests in their own pilot inbox. Brute accepts start, pause and status directly. The listener delivers pilot replies privately while the owner is in Play.

## Crewmate field guide

In the console, enter `/crew help` and close the console to browse sections and commands. The example field supports copying. Enter `/crew help build` for one command or `/crew help text build` for a private chat reference. Factorio's native `/help crew` points players to the guide. Escape or Close dismisses the menu.
