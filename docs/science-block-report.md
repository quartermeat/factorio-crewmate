# Science block worker report

## Changed files

- `directives/science-block.json`: game-exported factory blueprint with four iron and two copper drill feeds, six belt-fed furnaces, eight assemblers, an underground copper crossing, and a four-lab chain; construction, production checks, and a continuing coal refuel loop.
- `directives/science-block-power.json`: second boiler, pump, and two engines on the existing steam network.
- `directives/science-block-{iron,copper}-smelt.json`: independent material preparation loops.
- `mod/script/{hands,plan,works}.lua`: preserve underground output ghosts, mark drill lanes and route belt links, check actual pack consumption, and power electric drills.
- `bridge/directive.go`: register the belt link verb and retain nested blueprint alignment.
- `bridge/sciblock_integration_test.go`: fresh peaceful Space Age integration test with research flags and game speed as its only setup changes.
- `docs/science-block.md`: layout and operation.

## Checks

- `go test -run TestSciBlockDirectiveCompiles -v`: passes.
- `git diff --check`: passes.
- Socket-free Factorio 2.1.25 benchmark on a fresh peaceful Space Age seed 20260912, using only research flags and game speed: the construction and 30-minute checks completed; red assembler finished 127 packs, green assembler 122, labs consumed both, and `logistics-2` reached 58.6% research progress. The two underground belts built as an input/output pair.
- A second benchmark of the final directive passed both five-minute production checks and remained in the fuel loop for another 12,000 ticks. The labs consumed 35 red and 28 green packs, and research reached 11.7% progress before the benchmark ended deliberately.
- `go test ./...`: blocked by this sandbox's ban on local TCP listeners in the existing `TestOllamaBrainSendsTheSharedPrompt` test.
- `CREWMATE_INTEGRATION=1 go test -run SciBlock`: cannot start its RCON listener in this sandbox. The host coordinator should run it.

## Open

- The host integration test remains to be run outside the socket-restricted sandbox.
