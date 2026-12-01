# Standing Factorio victory EPM

The service supervises one private Factorio Space Age campaign. It waits for the existing runner's `bootstrap-complete` observation, then reads live Crew status, job, plan, recipes and a read-only victory probe each cycle. Claude receives only those observations in a one-shot, tool-free decision call. A fixed executor validates `hold`, `build`, `research`, or one of six implementation gaps. It never runs model text as shell, console commands, or directive payloads.

## Install and activate

From the integrated repository root:

```sh
ops/victory-epm/install.sh
systemctl --user enable --now factorio-victory-epm.service
systemctl --user status factorio-victory-epm.service
journalctl --user -u factorio-victory-epm.service -f
cat "$HOME/.local/state/factorio-victory-epm/status.json"
```

`WantedBy=default.target` makes this the only new boot-enabled unit. User lingering is already enabled on the target host. Stop it with `systemctl --user disable --now factorio-victory-epm.service`. The service neither starts nor restarts Factorio. The campaign runner remains the owner of its current save and server. If the server is absent after a reboot, status becomes `unavailable`; the EPM keeps retrying observation and sends no changing call. Recover the campaign through the runner's save policy after checking its logs and world identity. Do not use `campaign.sh start` to recover: it makes a fresh world.

Default paths are `~/.local/share/crewmate-campaign` for runner data, its private `crewmate` bridge binary and `rcon-password`, and `~/.local/state/factorio-victory-epm` for the EPM's atomic `status.json`, append-only `events.jsonl` and lock. The bridge connects only to `127.0.0.1:27016`. Flags allow changing paths for a separate fixture. No password enters the Claude prompt or service environment. Provider authentication stays in the user's Claude CLI configuration.

## Authority and progress

The runner's three fair bootstrap milestones are authoritative until its status says `bootstrap-complete`. If the runner reports `blocked` during bootstrap, the EPM reads live telemetry and asks Claude to diagnose it. Only `hold` or `delegate` are accepted then, so the game stays the runner's; a `navigation` gap covers a body that cannot move or reach resources. Only then may the EPM order a job, and only while `job_status=idle` and no plan runs. Build counts follow Crew's existing semantics: a pocket target for hand crafting, additional output for smelting, or a placement quantity. A new order is persisted as `action-prepared` before RCON; after an uncertain response or restart, the EPM observes the live job and inventory without resending. A running job is left to the mod's tick handler. Human replacement of an EPM job produces `blocked-owner`. A completed build needs inventory evidence or a completed `build` plan after the job ran; placement counts still need a game-side audit. Research feeding is reported separately from actual technology completion.

Claude decisions occur at most every two minutes. Provider failures back off. Invalid decisions never reach the game. The fixed read-only probe requires Space Age, and success requires the engine's finished state plus a platform at `solar-system-edge`; a report alone cannot claim victory. The broader continuous save lineage and fair-play evidence ledger remain essential to a final victory claim. See [campaign plan](../../factorio-win-epm/docs/win-campaign.md).

A failed plan or a 15-minute action without verified completion is recorded as a failed target. The EPM may ask Claude for a different prerequisite or a coding gap, but the same action fingerprint cannot be sent again without explicit state review. Seed changes, backward ticks and a changed game speed block the campaign.

If Claude chooses a missing capability, the EPM starts at most one supervised Codex worker in a dedicated worktree, using a fixed scope for power, research queue, automation, space travel, navigation or victory evidence. It checks the v2 report, diff whitespace and Go tests. It then pauses at `awaiting-integration` so the host EPM can review and integrate the code without silently replacing the running mod. After integration and any required safe server restart, acknowledge the exact job ID:

```sh
printf '%s\n' 'JOB_ID_FROM_STATUS' > "$HOME/.local/state/factorio-victory-epm/approved-worker-id"
```

The next cycle consumes the acknowledgment, waits ten minutes, and resumes. A failed worker, or one that cannot start, is recorded in `last_outcome` and cleared with exponential backoff (`worker-failed`), so the next decision can choose again within the five-job cap. At most one worker runs at a time and each gap is capped at five supervised worker jobs. `blocked-worker`, `blocked-action`, `blocked-gap`, `blocked-target`, and `blocked-evidence` are honest stop conditions for changing calls; inspect the JSON status and campaign logs. Do not delete the state file to erase an uncertain order.

If a human or another controller starts or replaces a job, the EPM latches `blocked-owner`. After the human job ends and ownership is intentionally returned, write `resume` to `~/.local/state/factorio-victory-epm/resume-owner`. The next cycle consumes it. Resolve any still-pending EPM order from live inventory and plan evidence before expecting another order.

## Verification

```sh
cd cmd/factorio-victory-epm && go test ./...
cd bridge && go test ./...
systemd-analyze verify ops/victory-epm/factorio-victory-epm.service
bash -n ops/victory-epm/install.sh
```

Each decision and worker brief includes the bounded local-work inventory at `~/.local/state/factorio-victory-epm/local-work.md`. `VICTORY_LIVE=1 go test -run 'TestLive' -v` runs the read-only probe and one Claude decision against the live campaign.

The Go fixture tests simulate bootstrap handoff, accepted jobs, lost action replies across restart, provider failure, and decision validation. A live campaign action and full Space Age victory require host observation; neither is inferred from a fixture.
