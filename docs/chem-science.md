# Chemical science extension

Run `red-science-power`, then `science-block`, then `oil-block`, then
`chem-science` on a fresh Space Age world with oil processing, plastics, sulfur,
engine, advanced circuit, automation 2, and chemical science unlocked. Queue a
technology that consumes red, green, and blue packs before starting the final
line. Crew does not alter the research queue.

`oil-block` first places a shared chest and deposits surplus carryover from the
red and green science build. It keeps construction plates, belts, poles, and up
to 1,500 coal on hand; the chest takes excess coal and other supplies so mining
the oil block's materials has inventory room. It then hand mines the
construction ore, smelts iron, copper, steel, and stone brick, and builds a
pumpjack at a crude-oil well. The refinery and two chemical plants use a
layout exported by Factorio 2.1.25. Runtime fluidbox
connections locate the crude, petroleum, and water ports. Crew marks pipe
ghosts between them, crafts the pipes, walks to each ghost, and places it from
its inventory. It adds a coal drill and a belt feeding the plastic plant, a
second offshore pump feeding sulfur, and poles extending the existing steam
network. The directive checks that both chemical plants finish a craft.

`chem-science` builds three assembling machine 2s and a stone furnace beside
the existing lab row. Its blueprint was also exported by Factorio 2.1.25.
Crew takes iron and copper plates from the science-block belts, takes plastic
and sulfur from the oil block, smelts steel, crafts the remaining solid
ingredients, and supplies the engine, advanced-circuit, and blue-pack
assemblers in a scripted loop. The blue assembler's output travels by inserter
and belt into the eastern lab of the existing red and green row. The loop runs
without a player or model deciding each step; Crew must remain active to carry
its input materials. Both directives tend the steam boilers at step boundaries.

The game computes all machine ports and routing endpoints. The pipe and belt
routes vary with the map and are marked as ghosts; Crew supplies every real
piece. The oil search checks generated ground within 1,000 tiles, then walks
targets on eight bearings at radii of 300, 600, 900, 1,200, and 1,500 tiles,
checking for oil after each leg. This needs the `plan.lua` change supplied in
`docs/chem-science-lua.patch`; without it, equal compass legs cycle around
the same ground. Longer pipe, belt, and power limits allow the block to connect
when the well is farther from the starting factory. Crew reports a failed step
if a route, resource, or build position cannot be found.

Verification in this worktree: `GOCACHE=/tmp/chemsci-go-cache go test -run
ChemSciDirectivesCompile -count=1 -v` passes. Disposable Factorio
`--test-scenario` runs loaded the mod and exercised pipe routing between a
pumpjack and refinery, a 16-belt and two-inserter item route between an
assembler and lab, and fair pickup from a real belt. The full fresh-world
integration test in `bridge/chemsci_integration_test.go` requires a host where
local TCP listeners are permitted:

    cd bridge
    CREWMATE_INTEGRATION=1 go test -timeout 100m -run ChemSciIntegration -v

The first host run stopped during oil-block with full pockets. After the bounded
chest deposit, the second host run reached the oil search and completed all 12
180-tile exploration legs without finding crude. Apply the Lua patch and rerun
the full integration test to verify the new search and chemical science.
