# Stallguard coding worker report

## Changed files

- `main.go`: added `-stall-window` with a 15-minute default.
- `clients.go`: added force research progress to the read-only victory probe.
- `supervisor.go`: persisted progress and research status, failed stalled EPM actions with `job_stop` and backoff, and marked host-owned plans `host-plan-stalled` without stopping them.
- `progress.go`: added persisted work watermarks and bounded six-hour research samples.
- `supervisor_test.go`: covered action stalls, progress reset, host ownership and restart persistence, and research pace.

## Checks

- `GOCACHE=/tmp/factorio-stallguard-go-cache go test ./...` — pass.
- `GOCACHE=/tmp/factorio-stallguard-go-cache go vet ./...` — pass.
- `git diff --check` — pass.

## Open items

- No live game probe was run. The task excludes the live server and campaign state.
- Research pace is based on observed technology counts. With sparse observations, the oldest count in the six-hour window is used as its baseline.

No commit, version bump, or changes outside `cmd/factorio-victory-epm/` were made.
