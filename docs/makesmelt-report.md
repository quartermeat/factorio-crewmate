# Make smelt and pinned walking report

## Result

- `make` now detects missing iron or copper plates in the full hand recipe tree. It inserts a bounded furnace sequence before retrying the same step: make and place a stone furnace, mine coal and ore, insert both, wait, take plates, and loop until the measured shortage is filled. Each inserted loop has unique labels and a limit; a make or craft step gets at most three smelting splices before failing with the remaining plate need.
- `craft` also uses the splice when a partial craft consumes more plates than the first expansion budgeted. It stores its absolute target on the paused step while the inserted furnace craft runs, then restores it on resume.
- Body recovery now measures progress toward the active path waypoint. Shoreline jitter cannot clear the pinned timer, while a legitimate route around water can move away from the final goal without being called stuck. After four sidesteps, the existing path request is discarded and retried from Crew's current position.
- Host follow-up: the shore test reached the far bank at (15.81, 1.81), 1.48 tiles from its (16.5, 0.5) goal. The `goto` step required 1 tile, but `Body` stopped at its fixed 1.5 tile arrival threshold and requested paths with the default 6 tile radius. `goto` now passes its `within` distance to `Body.walk_to`, which uses it for both path requests and arrival checks when it is tighter than 1.5 tiles.
- Added fresh-world tests for a 100 belt order from ore with no supplied plates, a direct craft that pauses for smelting without leaking its target into the furnace craft, and a route that becomes stale when a water barrier appears after pathfinding. The latter walks Crew into the shore; it never moves the body by script.

## Checks

- `cd bridge && go test ./...` — pass after the host follow-up change.
- `git diff --check` — pass.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 5m -run '^TestMakeSmeltPinnedBodyRepaths$' -count=1 -v` — blocked in this sandbox: `listen tcp 127.0.0.1:0: socket: operation not permitted`.
- Coordinator's earlier host run: both smelting tests passed. The pinned-body test failed only after reaching the far bank, at 1.48 tiles from a goal requiring 1 tile; see `/home/quartermeat/.local/state/factorio-victory-epm/jobs/makesmelt-r2/host-run.log`.

## Open

- Rerun `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 40m -run MakeSmelt -v` on a host that permits local listeners to confirm the tighter path radius completes the pinned-body test.
- Steel plate is outside this change. Its input is another plate, so it needs a separate two-stage furnace sequence.

No commit or version change was made.
