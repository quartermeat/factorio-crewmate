# Chemical science worker report

## Changed files

- `directives/oil-block.json`: oil extraction, refinery, plastic, sulfur, water, coal feed, power, and product checks.
- `directives/chem-science.json`: assemblers, steel furnace, scripted ingredient supply, and blue-pack belt into the existing lab row.
- `directives/chem-science-smelt.json`, `directives/chem-science-steel-smelt.json`: fair construction-material smelting.
- `mod/script/plan.lua`, `mod/script/works.lua`: marked machine lookup, exact marked placement, belt pickup, fluid and item ghost routes, product check, fuel tending, and oil exploration retries.
- `bridge/directive.go`: allowlist for those verbs.
- `bridge/chemsci_integration_test.go`: directive compile assertions and a fresh-world test that changes only research states and speed in setup, then checks blue assembler production and blue-required research progress.
- `docs/chem-science.md`: behavior, blueprint provenance, and verification instructions.

## Checks and evidence

- `cd bridge && go test ./...`: blocked in this sandbox. The suite's `httptest` listener receives `socket: operation not permitted`. An initial cached pass was not counted as verification. Using a writable Go cache reveals the listener denial.
- `cd bridge && GOCACHE=/tmp/chemsci-go-cache go test -run ChemSciDirectivesCompile -count=1 -v`: pass.
- Factorio 2.1.25 headless `--test-scenario` in `/tmp`: mod loaded; `fluid_link` marked 36 pipes between a pumpjack and refinery; `item_link` marked and Crew built 16 belts plus two inserters; `pickup_belt` moved a plate from a belt into Crew's inventory. A longer oil smoke run reached real ore mining and furnace output after fixing a fuel-step retry loop. These runs used disposable fixtures for focused verb checks, not the acceptance test.

## Open

- Run `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 100m -run ChemSciIntegration -v` on the host. No complete oil-to-blue playtest has passed in this sandbox.
- Inspect any failure's step and status. In particular, validate oil-patch exploration, the water pipe run, boiler fuel during long crafting steps, the blue output route into the occupied lab row, and research progress on `processing-unit`.
- The chemical-science machines use a scripted Crew supply loop. Crew must keep working for inputs to arrive; only the final blue-pack transfer is belt-fed. If the milestone requires all upstream inputs to flow through belts and inserters without Crew carrying them, this remains to be implemented.
- The coordinator owns the versioned integration commit and matching mod-version bump with a server restart; neither was part of this worker's owned paths.
