# Green science worker report

## Changed files

- `directives/green-science.json`: Crew mines and smelts its own construction
  materials, crafts and builds a game-exported six-assembler blueprint, stocks
  four iron chests and one copper chest, connects power, loads red packs, and
  checks green-pack production and lab consumption.
- `bridge/greensci_integration_test.go`: compile check plus a fresh peaceful
  Space Age world test. The test grants no items or machines, runs
  `red-science-power` then `green-science`, and checks assembler output,
  red/green consumption, chest presence, and lab power.
- `docs/green-science.md`: operation, prerequisites, finite-buffer limit, and
  commands.
- `docs/green-science-report.md`: this report.

## Checks and evidence

- `cd bridge && go test ./...`: pass.
- `git diff --check`: pass.
- Factorio 2.1.25 imported and exported the blueprint in a temporary map:
  6 assemblers, 12 inserters, 10 poles, 4 iron chests, 1 wooden chest, 1 lab.
- Offline Factorio benchmark of the exported layout with temporary machine and
  item fixtures: at game tick 5400, the green assembler had finished 6 packs
  and the lab had consumed 3 green packs while using red packs. This checks
  placement, inserter orientation, and machine flow, but not Crew construction.
- Fresh-world integration test: **not run here**. Its host helper failed to
  open a local listener (`listen tcp 127.0.0.1:0: socket: operation not
  permitted`) in this sandbox.

## Open

1. The coordinator should run
   `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 70m -run GreenScience -v`
   on a host allowing local RCON sockets. This remains the fair-play and
   fresh-construction gate.
2. The chests hold finite plate stocks. Existing `insert` selects a same-name
   chest by its current item count, which stocks the four empty chests in this
   fresh build. To refill a specific chest later, `insert` would need an
   `at` field resolved from a blueprint mark (for example,
   `iron-chest_2`) before calling `Hands.insert`. No Lua change was made here.

No commit or version bump was made.
