# Shared chest worker report

Status: partial. Implemented persistent chest designation, fair placement through `Hands.place` and the existing `make` handler, reach checked stash and fetch transfers, status with an explicit JSON contents array, MCP entries, a directive example, and a fresh world integration test.

## Changed files

- `mod/script/stash.lua`: chest state, placement, transfer, status serialization.
- `mod/script/plan.lua`: three plan handlers.
- `mod/script/api.lua`: four guarded remote calls.
- `mod/control.lua`: module require.
- `directives/stash.json`: placement and deposit example.
- `bridge/mcp.go`: four tool entries.
- `bridge/stash_integration_test.go`: fresh world mine, place, stash, fetch coverage.
- `docs/stash.md`: interface description.

## Checks

- `GOCACHE=/tmp/crewmate-stash-go-cache go test -run '^$' ./...` in `bridge`: pass (compiles).
- `GOCACHE=/tmp/crewmate-stash-go-cache go test -run 'TestDirectivesAllValidate|TestIncludeExpandsTheOtherDirective' ./...`: fail. `bridge/directive.go` rejects `shared_chest_place`; the other new verbs also need its allowlist. This file is outside owned paths.
- `GOCACHE=/tmp/crewmate-stash-go-cache go test ./...`: blocked by sandbox: `httptest` cannot listen on loopback (`socket: operation not permitted`). Initial invocation without GOCACHE also could not write the default Go cache.
- `GOCACHE=/tmp/crewmate-stash-go-cache go test -run '^TestIntegrationStashHandoff$' ./...`: pass, integration test skipped without opt-in.
- `git diff --check`: pass.
- Integration test: not run in this sandbox because hosting Factorio requires a local listener. Coordinator owns host run.

## Open items

1. Add `shared_chest_place`, `stash`, and `fetch` to the verb allowlist in `bridge/directive.go` and rerun Go tests. I requested ownership expansion; no answer arrived during this job.
2. Run `CREWMATE_INTEGRATION=1 go test -timeout 30m -run Stash -v` on a host that permits local sockets; inspect any runtime API issues.
3. The integration test uses a controlled site with a `tree-01` so Crew can craft a wooden chest from mined wood. This path is not yet confirmed against a live Factorio server.

No commit or version bump was made.
