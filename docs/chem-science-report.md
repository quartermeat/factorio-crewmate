# Chemical science oil-search follow-up

## Changed files

- `directives/oil-block.json`: search for oil within 1,000 tiles, then request up to 40 outward exploration legs on five 300-tile-spaced rings. Widen downstream crude/water pipes, coal belt, coal search, ghost construction, and power linking for a distant well. Preserved the earlier shared-chest and inventory fix.
- `docs/chem-science-lua.patch`: exact, unapplied patch for `mod/script/plan.lua`. The existing explore verb walks equal compass legs from Crew's current position and cycles near its starting point. The patch adds an optional ring target centred on the first failed resource lookup, while leaving ordinary exploration unchanged. It is required for the directive's `explore_pattern` field to work.
- `bridge/chemsci_integration_test.go`: preserved the coordinator's `oil-gathering` research setup and the earlier diagnostic failure output.
- `docs/chem-science.md`: document the search geometry, route reach, and verification state.

## Checks

- `cd bridge && go test ./...`: pass.
- `git apply --check docs/chem-science-lua.patch`: pass.
- `git diff --check`: pass.

## Open

- The coordinator must review and apply `docs/chem-science-lua.patch` in a separately owned Lua change. With the Lua file unchanged, the directive's ring pattern is ignored; increasing the leg count alone repeats the same area. The full acceptance goal therefore remains unverified.
- Run `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 110m -run ChemSciIntegration -count=1 -v` on the host after applying the patch. The worker sandbox cannot start the local RCON listener. The last host run stopped after 12 exploration legs without finding crude oil; see `/home/quartermeat/.local/state/factorio-victory-epm/jobs/chemsci3/latest-run.log`.
- The extended pipe, belt, and power reaches are based on the search bound; downstream production and blue-science research still need the host test.
