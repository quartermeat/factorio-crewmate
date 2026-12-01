# Line upkeep coding-worker report

Status: partial verification. Implementation is in `worker/refit`; no commit or version bump.

## Changed files

- `mod/script/plan.lua`, `mod/script/conditions.lua`, `mod/script/works.lua`, `mod/script/upkeep.lua`: record Crew-marked burner drill lines; inspect depleted and fuel-starved drills, nearby furnaces and boilers; find live ore for an electric replacement; ghost a connected belt route; craft and build it; link power; verify the route and mine the dead drill. Finished science packs can be collected from assemblers. Fuel goes through `fuel_all`.
- `bridge/directive.go`, `directives/line-upkeep.json`: register the upkeep verbs and a directive with on-demand smelting, repair, refueling and collection loops.
- `cmd/factorio-victory-epm/clients.go`, `supervisor.go`, `supervisor_test.go`: probe assemblers by recipe, status, finished products and output; service stalled lines, wait for working ones, collect output and deliver carried packs to labs before requesting hand crafting. Added supervisor tests.
- `bridge/upkeep_integration_test.go`: fresh-world red power and red science setup, resource removal under a burner drill, replacement and production assertions, fuel starvation and repeat-run check. Added directive compilation check.

## Checks

- `cd cmd/factorio-victory-epm && GOCACHE=/tmp/factorio-refit-gocache go test ./...`: pass.
- `cd bridge && GOCACHE=/tmp/factorio-refit-gocache go test -run 'TestLineUpkeepCompiles|TestRedScienceDirectivesCompile' ./...`: pass.
- Offline Factorio benchmark on a fresh throwaway world, 120 ticks with the updated mod: pass; the mod control script loaded and ticked without errors.
- `cd bridge && GOCACHE=/tmp/factorio-refit-gocache go test ./...`: blocked by sandbox denial of local TCP listener in `TestOllamaBrainSendsTheSharedPrompt` (`socket: operation not permitted`).
- `cd bridge && CREWMATE_INTEGRATION=1 GOCACHE=/tmp/factorio-refit-gocache go test -timeout 70m -run Upkeep -v`: blocked at `freePort` before the throwaway server starts (`listen tcp 127.0.0.1:0: socket: operation not permitted`).
- `git diff --check`: pass.

## Open items

- Run the full bridge suite and `TestUpkeepIntegration` on a host with local TCP sockets. The integration path has not been exercised end to end in this sandbox.
- Older saves have no drill-line records. Upkeep reconstructs science lines from burner drills beside belts and infers ore from the nearest live patch; ambiguous old layouts may need manual inspection.
- The repair directive stocks 100 iron and 50 copper plates per replacement. A viable belt route near its 120-tile limit can need more iron than that; the make step will stop with the shortage rather than conjure materials.
- `agent-bridge snapshot` reported this active refit job and the green-science job as `lost`; the coordinator should inspect bridge state before integration.

## Artifacts

- Throwaway offline benchmark: `/tmp/factorio-refit-bench-BpIYr6/`.
