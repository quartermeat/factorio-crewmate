# Red science line

`red-science-power` is a small Crew-built steam bootstrap for a fresh world. It
mines ore and coal, smelts plates, crafts a pump, boiler, engine and small pole,
then builds and fuels them on a suitable shore. If a steam network already
exists, start with `red-science` instead. The bootstrap checks that steam
actually reaches its engine before reporting completion.

`red-science` uses burner drills because the electric drill is itself locked
behind red science. It mines and smelts its own construction materials, crafts
the machines and belts, finds iron and copper patches, and stamps a compact
blueprint with two furnaces, gear and science assemblers, four transfer
inserters, a lab and small poles covering every inserter. It routes a belt from
each drill to the appropriate
furnace, joins the poles to the existing steam network, builds the ghosts from
its inventory, sets assembler recipes and fuels the four burner machines.

The line needs automation, automation science pack, electronics and steam power
researched. It also needs a queued technology that uses red packs; the directive
never changes the queue. It verifies pack production and lab consumption over
30 game minutes, topping up the burner drills and steam boiler from Crew's
carried coal. The blueprint strings in both directives were imported and
exported by Factorio 2.1.25 in a throwaway world.

Run the fast checks with `cd bridge && go test ./...`. Run the fresh Space Age
end-to-end check on a host that permits local RCON sockets with
`cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 50m -run RedScience -v`.
The test uses a peaceful throwaway map and grants only the four starting
research states. Crew supplies and builds all machines and materials.
