# Green science line

`green-science` builds a compact six-assembler line for logistic science packs. Crew
mines and smelts its construction iron and copper, crafts the machines, places a
Factorio-exported blueprint, connects the poles to the existing steam network,
and stocks four iron-plate chests and one copper-plate chest. Inserters move
plates from those chests into gear, belt, circuit, inserter, and cable assemblers.
Other inserters transfer the intermediate items into the green-pack assembler
and the finished packs into a powered lab.

The directive hand-crafts ten red packs and loads the same lab, then sets the
green-pack recipe immediately before observing production. It requires a queued
technology consuming both red and green packs. It never changes the research
queue. `check_production` requires the green assembler to finish a pack after
the observation begins and a lab to consume one during the next 30 game minutes.
It also tops up the steam boiler from Crew's carried coal.

The plate chests are finite input buffers. The machines run without further
direction while those buffers hold plates; continued production requires
replenishing them. The current `insert` verb chooses among same-name chests by
their contents, so the directive stocks the four iron chests with four separate
inserts. A targeted `insert at <blueprint mark>` verb would make replenishment
more reliable and let a later directive refill each named chest directly.

Run `cd bridge && go test ./...` for the fast checks. On a host that permits
local RCON sockets, run
`cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 70m -run GreenScience -v`.
That test creates a fresh peaceful Space Age world, sets only starting research
and game speed, queues `logistics-2`, and runs `red-science-power` followed by
`green-science`. It grants no items or machines. The blueprint was exported by
Factorio 2.1.25 in a throwaway map.
