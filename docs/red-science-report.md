# Red science worker report

## Changed files

- `directives/red-science.json`: material preparation, burner ore feeds, factory layout, power connection, fuel top-ups and production verification.
- `directives/red-science-power.json`: Crew-built steam bootstrap for the isolated test world.
- `mod/script/works.lua`: burner drill placement, factory site search and obstacle-aware belt routing.
- `mod/script/hands.lua`: recipe setting and ordered blueprint layout marks.
- `mod/script/plan.lua`: narrow handlers for power discovery, fueling, recipes, steam and production checks.
- `bridge/directive.go`: verb allowlist.
- `bridge/redsci_integration_test.go`: fresh Space Age world with no item grants; production and lab assertions.
- `docs/red-science.md`: operation and verification notes.

## Checks

- `GOCACHE=/tmp/redsci-go-cache go test -run 'RedScienceDirectivesCompile|Directive' ./...` — pass.
- Factorio 2.1.25 imported and exported both blueprint strings in a throwaway world — pass.
- Factorio 2.1.25 Space Age map creation with the modified Crewmate mod — pass.
- Factorio 2.1.25 offline benchmark, fresh peaceful Space Age map, 410,000 ticks — pass. Steam bootstrap finished at tick 58,860. Red science finished at tick 393,360 after its 30 game minute observation: the marked assembler finished 24 packs, and labs consumed 20. Evidence: `/tmp/redsci-benchmark-uq4koro0/script-output/redsci-progress.log` and `/tmp/redsci-benchmark-uq4koro0/directions.zip`.
- `git diff --check` — pass.
- `cd bridge && go test ./...` — unavailable in this worker sandbox: Go's default cache is read-only; with a `/tmp` cache, a socket-based test fails at `listen tcp6 [::1]:0: socket: operation not permitted`.
- `CREWMATE_INTEGRATION=1 go test -timeout 50m -run RedScience -v` — requires coordinator's host environment with local sockets.

## Open

The host RCON integration check remains to be run by the coordinator. This worker did not touch the live campaign, change versions, commit, or restart a server.
