# Science block route worker report

## Round 5: copper feed correction

The host dump shows copper plates leaving the first copper furnace for red
science, while the second copper furnace's ore pickup belt and the cable
assembler's plate pickup belt are empty. The static blueprint traces the
second drill through an underground entrance, then the second furnace and
the cable plate belt. `belt_link` previously accepted an approach from either
side of that entrance, but an underground entrance only accepts a side feed
on one half of its tile. The router now requires an approach from behind the
entrance, so the ore enters the tunnel. This is the likely broken link;
the host run is needed to confirm it.

The green production check now tests the cable assembler immediately after
the red production check. If it has made no cable and has no copper plates in
its input, the directive stops with a copper feed error naming the drill,
underground ore bus, furnace, and plate belt. The compile check requires this
guard in the green step. A host failure dump now includes copper drill status,
furnace source and output, and underground belt directions and contents.

Round-5 changes: `mod/script/works.lua`, `mod/script/plan.lua`,
`directives/science-block.json`, `bridge/sciblock_integration_test.go`,
`docs/science-block.md`, and this report. Earlier uncommitted changes remain.

Round-5 checks: `cd bridge && go test ./...` passed; the directive parsed as
JSON; `git diff --check` passed. The worker's integration attempt stopped
before the game started because `listen tcp 127.0.0.1:0` is denied by the
sandbox. `luac` is unavailable here. The host integration still needs a rerun.

## Round 4: green pack host failure

The round-3 host test built the block and verified red packs, then stopped at
133/140: the marked green-pack assembler made zero packs over five game minutes.
The saved host log reports no assembler inventories, inserter targets, or plate
contents, so it does not identify which upstream input starved. A static trace
of the blueprint finds the intended links: iron plates feed gears and belts,
copper plates feed cable, and the circuit and inserter chains lead to the green
assembler. Their actual runtime state remains unverified.

`bridge/sciblock_integration_test.go` now dumps every assembler's recipe,
status, energy, input and output inventories, and production count on a science
block failure. It also dumps every inserter's status, held item, pickup and
drop positions, and the machines or belt contents at those positions. The
positions come from Factorio's inserter properties, avoiding a direction
conversion in the diagnostic.

The requested `cd bridge && go test ./...` passed. The local integration attempt
stopped before the game started because this sandbox rejects
`listen tcp 127.0.0.1:0` with `operation not permitted`. The host run still needs
to be rerun with this diagnostic; production has not yet been demonstrated.


## Result

The round-2 host run reached construction, then failed because the marked-stage checkpoint skipped the stamp without restoring its entity marks. The checkpoint now saves those marks. A separate live seed ran short of wood while crafting poles; crafting now gathers missing raw inputs and retries. Changes remain uncommitted; the host integration still needs a rerun.

## Host run diagnosis and correction

- The coordinator's BlockRoute run reached step 99/145, then failed while stamping a transport belt at `-9.5,6.5`.
- The exported factory blueprint contained a `small-electric-pole` and a `transport-belt` at the same blueprint position, `18.5,-7.5`. `find_site` checked each entity against the world separately, so it accepted the site; `stamp_resuming` placed the pole and then correctly rejected the colliding belt ghost.
- Moved that pole one tile east within the blueprint, to `19.5,-7.5`. It remains near the inserter and adjacent poles; the belt route retains its original position. Added a compile test that decodes the factory blueprint and rejects entities sharing a position.
- The round-2 BlockRoute run reached step 110/130, after building the stamped factory, but `set_recipe` lacked `assembling-machine-1_1`. The `marked` checkpoint had stored only `true`; it now stores the plan marks, anchor, and site, so the resume handler restores those positions.
- The live seed 3982612169 stopped during a 50-pole craft at 47 poles. When a craft cannot start a further batch, the plan now recalculates missing raw inputs from actual inventory and splices mining steps before retrying the same target.

## Changed files

- `directives/science-block.json`: find copper near iron, site the factory near the patch midpoint, make underground belts for obstacle crossings, cap the initial coal gather at 300, refill fuel in batches of 100, and checkpoint completed stages for reruns.
- `directives/science-block.json`: corrected the pole and belt overlap in the embedded factory blueprint after the first host failure; the marked-stage checkpoint now saves marks.
- `mod/script/works.lua`: accept a resource-search origin, reuse matching factory or power blueprint pieces on rerun, and route ore belts with yellow underground pairs across short occupied spans. The search has a 50,000-node cap and a 400-tile directive limit.
- `mod/script/plan.lua`: run stage checkpoints, restore marks on resume, persist the chosen factory and power sites, use the resumable stamp, replenish coal during refuel steps, and gather missing raw inputs during a partial craft.
- `bridge/directive.go`: allow the checkpoint verbs.
- `bridge/sciblock_integration_test.go`: check compiled site, fuel, and resume settings; add a crowded-world variant that builds red science first, reruns science-block after layout marking, and checks both assembler-made packs and research progress.
- `bridge/sciblock_integration_test.go`: decode the factory blueprint and reject duplicate entity positions before starting a game; assert that the marked checkpoint saves marks.
- `docs/science-block.md`: describe routing, fuel, reruns, and the crowded test.

## Checks

- `cd bridge && GOCACHE=/tmp/blockroute-go-cache go test -run '^TestSciBlockDirectiveCompiles$' -count=1`: pass, including the new blueprint collision assertion.
- `cd bridge && go test ./...`: returned a cached pass once, but a fresh run cannot complete in this sandbox. The default Go cache is intermittently read-only; with `GOCACHE=/tmp/blockroute-go-cache`, `TestOllamaBrainSendsTheSharedPrompt` panics because the sandbox forbids its loopback listener.
- `python3 -m json.tool directives/science-block.json`: pass.
- `git diff --check`: pass.
- `cd bridge && go test ./...`: cached pass after the round-3 changes. Uncached with the default Go cache stops at a read-only cache entry; with `GOCACHE=/tmp/blockroute-go-cache`, `TestOllamaBrainSendsTheSharedPrompt` cannot open a loopback listener in this sandbox.
- `cd bridge && GOCACHE=/tmp/blockroute-go-cache go test -count=1 -run '^TestSciBlockDirectiveCompiles$' ./...`: pass after the round-3 changes.
- `cd bridge && GOCACHE=/tmp/blockroute-go-cache CREWMATE_INTEGRATION=1 go test -timeout 2m -run '^TestBlockRouteIntegration$' -v`: blocked by the worker sandbox before the game started: `listen tcp 127.0.0.1:0: socket: operation not permitted`.

## Open

- Rerun `cd bridge && CREWMATE_INTEGRATION=1 go test -timeout 110m -run BlockRoute -v` where local listeners are permitted. The saved marks and craft retry have not yet passed in Factorio.
- If the game run finds a corridor requiring more than the 20 underground-belt items reserved by the directive, increase or compute that supply before building the ghosts.
