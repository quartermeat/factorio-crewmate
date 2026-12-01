# Factorio campaign runtime

## Worker result, 2026-11-30

**Partial: host launch flag conflict fixed; live milestone still unobserved.** The host's first attempt generated a fresh world, then Factorio exited with `--rcon-port cannot be used with --rcon-bind`. Campaign mode now passes only `--rcon-bind 127.0.0.1:27016` and `--bind 127.0.0.1:34198`; ordinary `serve` retains `--rcon-port` and `--port`. The restricted worker sandbox rejects local TCP binds, so it cannot prove the corrected host launch or physical progress. The EPM can rerun the command below outside this sandbox.

The campaign is an opt-in three-step bootstrap, not a victory runner. It summons Crew with no personality, hand-mines 20 coal, smelts 10 iron plates, then smelts 10 copper plates. Each step advances only after `plan_status` says `done` and Crew's inventory has risen by the requested amount. The supervisor writes an atomic JSON observation under its private data directory. A failure, replacement plan, timeout, or insufficient inventory blocks advancement and leaves the world available for inspection. It uses the existing fair-play directives, with no grants or technology manipulation. Subsequent Space Age research, factory, platform, and victory milestones remain to be implemented from the EPM's [campaign plan](../../factorio-win-epm/docs/win-campaign.md).

## Isolated host launch

Run from this worktree root **outside the restricted worker sandbox**:

```sh
scripts/campaign.sh start
scripts/campaign.sh status
scripts/campaign.sh observe
tail -f "$HOME/.local/share/crewmate-campaign/bridge.log"
# When intentionally ending this campaign:
scripts/campaign.sh stop
```

`start` builds a private bridge binary, stages the currently enabled user mods in a private mod directory, and creates a fresh session save in a private data directory. It does not use `-save`, touch shared `~/.factorio/mods`, or stop another server. It requires the installed mod list to enable base, Crewmate, Space Age, quality, recycler, and elevated rails. It passes that private directory to **both** Factorio `--create` and `--start-server`. The game binds to `127.0.0.1:34198`; RCON binds to `127.0.0.1:27016`. The bridge's campaign mode requires these exact ports and passes Factorio `--bind` and `--rcon-bind` explicitly. `status` reads the latest campaign observation; `observe` makes live `status` and `plan_status` calls. `stop` sends SIGTERM only to the recorded campaign bridge PID, whose server child gets SIGTERM through the bridge.

The host may rerun `scripts/campaign.sh start` after the prior failed attempt. It will build the updated bridge and create another unique fresh session; the failed world's save remains untouched. Code inspection confirms `summon` with no connected player uses `Body.ensure` at Nauvis origin and can produce a body without a personality. This needs live confirmation before claiming autonomous mining.

A fresh map generation test in the worker sandbox used the staged mod directory and printed Factorio 2.1.25, the Space Age feature flags, and loading of `elevated-rails`, `recycler`, `quality`, `space-age`, and `crewmate`. The game save was created successfully at `/tmp/crewmate-campaign-worker/data/fresh-map-check.zip`. That test did not host the world or exercise Crew.

## Required host observations

1. Before launch, check `ss -ltnup` for ports 27016 and 34198 and inspect game processes. Preserve any occupied session. Run the launch command and record the printed fresh-world path, bridge/server PIDs, and enabled mods in the server log.
2. Run `scripts/campaign.sh status` and `scripts/campaign.sh observe` at start and while coal mining. Confirm a body exists with no connected player, `plan_status.name=mine-coal`, and game tick and inventory changes. A `milestone-complete` coal result requires a `done` plan and at least 20 more coal in Crew inventory than the recorded `before` value. Check the live status readback, not just the JSON file.
3. Continue observing the two smelt milestones and their actual inventory increases. `bootstrap-complete` means only these three physical milestones passed. It is not a Space Age win.
4. The EPM owns the private graphical observer. Verify a mapped native Factorio client on a private display, frame content, a loopback-only VNC listener, and the viewer's measured outer area near one eighth of the current monitor work area. Keep the physical desktop interaction limited to the viewer. Follow `../factorio-win-epm/docs/display-requirements.md`.
5. If a plan blocks, record its exact `plan_status.error`, inventory, tick, server log, and save path. Do not resend a changing call before reading the current state. Continue only after the failure is understood.

## Verification performed in this worktree

| Check | Result |
| --- | --- |
| `cd bridge && GOCACHE=/tmp/crewmate-go-cache go test -run 'TestCampaign|TestDirectivesAllValidate|TestDefaultSessions' ./...` | Pass |
| `cd bridge && GOCACHE=/tmp/crewmate-go-cache go build -o /tmp/crewmate-campaign-build .` | Pass |
| Factorio `--help` | Confirms `--bind ADDRESS[:PORT]` and `--rcon-bind ADDRESS:PORT`; corrected campaign argument list contains neither `--port` nor `--rcon-port` |
| `bash -n scripts/campaign.sh` and `git diff --check` | Pass |
| Fresh `factorio --create ... --mod-directory /tmp/crewmate-campaign-worker/mods` | Pass; Space Age set loaded |
| `cd bridge && GOCACHE=/tmp/crewmate-go-cache go test ./...` | Blocked at existing `TestOllamaBrainSendsTheSharedPrompt`: `httptest` cannot bind a socket (`operation not permitted`) |
| `CREWMATE_CAMPAIGN_HOME=/tmp/crewmate-campaign-worker GOCACHE=/tmp/crewmate-go-cache scripts/campaign.sh start` | Correctly exits 1 and reports sandbox RCON bind failure; no server started |
| Live before/after progress, autonomous mining, observer geometry | Not obtainable in this sandbox |

No changes were made to `mod/`, other sessions, global configuration, or installed software. No commit or push was made.

## Restart and resume (v0.17.0)

- `scripts/campaign.sh restart`: saves the running world with `/server-save`, copies it to `*-before-restart-<time>.zip`, stops the bridge, rebuilds it, and continues the same world with `serve -campaign -resume -save <that world>`. Use it to deploy mod or bridge changes without losing progress.
- `scripts/campaign.sh resume SAVE.zip`: after a reboot, continues from an explicit save inside `data/sessions/`. Run without SAVE to list candidates.
- Resume is refused unless the previous `campaign-status.json` says `bootstrap-complete`, the save is inside this campaign's sessions directory, and the reloaded tick is not earlier than the verified one. A fresh world remains the only way to start a campaign.
- The live deployment runs from `~/worktrees/factorio-live` (a detached checkout of a release tag). `~/.local/share/crewmate-campaign/mods/crewmate` links to its `mod/` directory.
