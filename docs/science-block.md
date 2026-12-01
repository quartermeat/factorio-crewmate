# Red and green science block

`science-block` builds one belt-fed production block after `red-science-power`.
It smelts its own construction plates, adds a second boiler and two engines,
then builds four electric iron drills and two electric copper drills. The
drills feed six stone furnaces by belt and inserter. Furnace output belts feed
gear, belt, inserter, circuit, cable, red-pack, and green-pack assemblers.
There are no plate input chests. Two copper drills feed separate furnaces: one
supplies cable and circuits, the other supplies the red-pack assembler.

The red assembler feeds the first of four labs. Side-facing inserters pass red
packs along the lab row to the last lab, which also receives green packs from
the green assembler. A queued red-and-green technology can therefore progress
in the same lab. Crew does not change the research queue.

The steam and factory blueprints in `directives/science-block*.json` were imported and
exported by Factorio 2.1.25 on a throwaway map. The `belt_link` verb connects
each drill output to a marked belt at the fixed ore bus without placing a real
machine. An underground pair carries the right copper ore feed beneath the iron
bus. The iron row has a shared belt under all four drills. The two copper
drills have separate output belts. Pole runs connect the added steam block,
factory, and drills to the original network.

Furnaces and boilers burn coal that Crew mined. Crew refuels them during both
five-minute production checks and then remains on a scripted fuel loop. It mines
more coal from a real patch when its pockets run low, and calls `fuel_all` every
3,600 game ticks. The work continues without a brain or player online until
someone directs Crew to stop. Ore and plate inputs remain automated. Each
production check requires a new assembler-made pack and lab consumption.

Run `cd bridge && go test ./...` for fast checks. On a host with local TCP
listeners, run
`cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 80m -run SciBlock -v`.
The integration test starts a fresh peaceful Space Age world, sets only the
listed research flags and game speed, queues `logistics-2`, and runs
`red-science-power` followed by `science-block`. It grants no items or machines.
