# Repair verb worker report

## Changed files

- `mod/script/plan.lua`: added the `repair` plan handler. It selects damaged friendly entities by lowest health fraction, walks into reach, spends pocket repair-pack durability before healing, records each result, and reports missing packs or a missing pinned target.
- `bridge/directive.go`: admitted `repair` in directive validation.
- `bridge/repair_integration_test.go`: added a real-world repair test that checks full health, a repair record, and pack consumption.
- `docs/PILOT.md`, `docs/PILOT-MATE.md`: updated the existing repair guidance.

## Checks

- `cd bridge && go vet ./...`: pass.
- `cd bridge && go test ./...`: pass.
- `git diff --check`: pass.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -run RepairIntegration -count=1 -v`: blocked in the sandbox at `listen tcp 127.0.0.1:0: socket: operation not permitted`.
- Host-access retry: approval request failed, so the integration test remains unverified.

## Open

- Run the repair integration test with local socket access. The new Lua handler and integration fixture have not been exercised against Factorio in this sandbox.
