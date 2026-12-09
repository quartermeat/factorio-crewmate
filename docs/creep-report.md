# Creep verb report

## Changed files

- `mod/script/plan.lua`: Added a stateful `creep` handler that chooses a nest, walks into placement range, places and loads pocket gun turrets, retreats, checks the cluster, tops up ammunition, and mines surviving turrets after success or failure.
- `bridge/directive.go`: Allowed `creep` in directive validation.
- `bridge/creep_integration_test.go`: Added a non-peaceful Factorio world fixture and checks for a cleared spawner and recovered turret.
- `docs/creep-report.md`: Recorded the implementation and checks.

## Checks

- `cd bridge && go vet ./...`: passed.
- `cd bridge && go test ./...`: passed.
- `git diff --check`: passed.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -run CreepIntegration -count=1 -v`: blocked at `listen tcp 127.0.0.1:0: socket: operation not permitted`. An escalated rerun was rejected by automatic approval review (`approval request failed`).

## Open items

- Run the integration test where local sockets are allowed. The live Factorio placement, combat, and turret recovery path remains unverified.
