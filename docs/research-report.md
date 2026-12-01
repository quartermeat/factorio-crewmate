# Research campaign action report

## Findings

- `mod/script/job.lua:300` validates one explicit technology before `LuaForce.add_research`. It refuses unknown, researched, disabled, trigger, prerequisite-locked, and duplicate technologies. Accepted actions go to a bounded job-side queue log and the existing event log.
- `mod/script/job.lua:328` reads current research, queue, progress, sorted researched technologies, and sorted researchable technologies with unit cost and ingredients. `mod/script/api.lua:39` serializes list fields as JSON arrays, including when empty.
- `mod/script/job.lua:102` exposes `last_research.researched` and `outcome` in idle job status. A science delivery ending in an unpowered lab is `supplied`, while later force research completion is reported as `researched`. Existing job lifecycle remains unchanged.
- `bridge/mcp.go:118` exposes both calls. `bridge/main.go:172` already forwards arbitrary named remote calls, so it needs no change.

## Changed files

- `mod/script/api.lua`
- `mod/script/job.lua`
- `bridge/mcp.go`
- `bridge/research_integration_test.go`

## Checks

- `cd bridge && go test ./...`: passed once before the last test addition. A later run with a fresh `/tmp` Go cache compiled but stopped in the existing `TestOllamaBrainSendsTheSharedPrompt`: this sandbox denies `httptest` localhost listeners.
- `cd bridge && GOCACHE=/tmp/factorio-research-gocache go test -run 'TestResearchCampaignTools|TestInitializeAndListTools' -v`: passed after all changes.
- `cd bridge && CREWMATE_INTEGRATION=1 go test -run TestIntegrationQueueResearch -v`: Factorio map creation succeeded, then the test could not start its isolated server because this sandbox denies `listen tcp 127.0.0.1:0`.
- `git diff --check`: passed.

## Open

- Run the full Go suite and `TestIntegrationQueueResearch` on the host with localhost listeners available. The integration test uses Crew's normal crafting jobs without research grants, console state mutation, or game speed changes; its completion path has not been observed here.
- Coordinator handles the mod/version bump and restart on integration. No commit was made.
