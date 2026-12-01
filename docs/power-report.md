# First power worker report

## Diagnosis

The first host run reached step 19/71 after 546 seconds. The expanded smelt loop returned from distant ore patches but searched only 32 tiles for a furnace. Its second furnace guard checked only 24 tiles around the moving body, and `include build` did not apply that guard to its `make` step because `make` already had a carrying condition. It kept mining stone and crafting furnaces. A focused expansion test also found the copper loop checking iron inventory: `Directive.expand` resolves nested maps in place, so including the same parameterized smelt directive twice shares its first set of conditions with the second include.

## Changes

- `directives/smelt.json`: furnace `make` and `place` steps now each check whether the furnace already exists across the directive's reach. This keeps the second furnace optional and prevents repeated crafting after travel. The fuel and ore conditions and insert steps search the same reach, so Crew can return from mining to fuel and load its ovens.
- `directives/first-power-copper-smelt.json`: an isolated copper smelt directive prevents the current nested include mutation from carrying iron conditions into the copper loop. It uses the same smelt steps and a copper loop label.
- `directives/first-power.json`: includes the isolated copper directive. Its existing game exported five entity blueprint and fresh start sequence remain in place.
- `bridge/power_integration_test.go`: the fast compile test asserts distinct iron and copper loop targets, guarded furnace creation and placement, and fuel and ore top ups that search the furnace reach. The Space Age integration fixture remains unchanged.

No Lua files changed. No commit or version bump was made.

## Checks

- `GOCACHE=/tmp/crewmate-power-go-cache go test -run 'Test(FirstPower|Include|DirectivesAllValidate|EveryStartingMaterial|MaterialDirectives)' ./...` from `bridge`: pass.
- `GOCACHE=/tmp/crewmate-power-go-cache go test ./...` from `bridge`: blocked by the sandbox at `TestOllamaBrainSendsTheSharedPrompt`, where `httptest` cannot open a local listener (`socket: operation not permitted`).
- `GOCACHE=/tmp/crewmate-power-go-cache CREWMATE_INTEGRATION=1 go test -timeout 45m -run '^TestIntegrationFirstPower$' -v` from `bridge`: map creation succeeded; `freePort` was blocked by the same sandbox listener restriction. Live completion and sustained lab charge are not verified yet.

## Open

- Coordinator: run `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 45m -run '^TestIntegrationFirstPower$' -v` on the host, then run `go test ./...` there.
- The shared nested map mutation in `bridge/directive.go` is outside this worker's owned paths. The copper directive isolates this task, but the general include expander still needs a deep copy fix in a separately owned change.
