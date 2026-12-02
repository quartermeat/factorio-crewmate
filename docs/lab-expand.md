# Lab row expansion

`lab-expand` extends the powered lab-to-lab chain by one lab when research is
running and the science line is producing. The directive checks the next site
before gathering materials. It smelts missing iron and copper plates using the
existing `smelt` directive, crafts a lab and inserter with `make`, marks only
ghosts, then uses `build_ghosts` and `power_link` for both labs and inserters. A
final check requires the new lab and feeder on the fed row's electric network,
and confirms that the feeder picks up from an existing lab and drops into the
new one. It reports the new lab's current pack count.

The live row is found from lab entities and directed inserters, rather than
assuming the blueprint's world position or orientation. The initial
`science-block` blueprint has four labs; its side-facing inserters move packs
from east to west. The finder tries the downstream end, the upstream end, then
all sides of powered labs in the chain. It checks both the lab and feeder
footprints and skips blocked candidates before gathering materials. It fails
only when no adjacent site fits. Each run adds one lab fed by an inserter from
an existing lab.

The victory EPM uses the probe's existing `placed["lab"]` count. It requests
`lab-expand` when a science line is working and the decision would hold. It
stops at 12 labs. A failed expansion is remembered for that lab count, so the
same blocked site is not requested repeatedly. A running host plan retains
priority.

The three verbs are registered in `mod/script/plan.lua` and allowed in
`bridge/directive.go` on the current branch.

Validation: `cd cmd/factorio-victory-epm && go test ./...` and
`cd bridge && go test ./...`. On a host with Factorio and local TCP listeners,
`cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 90m -run LabGrow -v`
starts a fresh peaceful Space Age world and changes only research flags and
game speed. It grants no items or real entities.
