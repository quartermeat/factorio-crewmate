# Salvage worker report

## Changed files

- `mod/script/salvage.lua`: bounded crash-site search, edge approach, real inventory transfer, timed mining, per-target outcomes.
- `mod/script/plan.lua`, `mod/control.lua`: register and run the salvage verb.
- `directives/salvage.json`, `bridge/directive.go`: directive and allowlist.
- `bridge/salvage_integration_test.go`: disposable Space Age map, wreck and spaceship fixture, directive execution and inventory assertions.
- `docs/salvage.md`: command and behavior.

## Checks

- `cd bridge && go test ./...`: pass.
- `git diff --check`: pass.
- `CREWMATE_INTEGRATION=1 go test -timeout 20m -run Salvage -v`: Space Age map creation passes; test stops before RCON because this sandbox rejects `listen tcp 127.0.0.1:0` with `socket: operation not permitted`.

## Open

- Run the integration test on a host that permits local listeners to verify runtime inventory and mining behavior.
- No commit or version bump, as assigned.
