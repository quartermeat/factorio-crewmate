-- Run from the repository root with lua tests/brute_search.lua.
local tick, plan, machines
game = {tick=0}
storage = {}
script = {on_nth_tick=function(_, callback) tick=callback end}
local inventory = {get_item_count=function() return 0 end}
machines = {}
for id=1,2 do
  machines[id]={type="boiler", name="boiler", unit_number=id, burner={}, position={x=id,y=0},
    get_fuel_inventory=function() return inventory end, can_insert=function() return true end}
end
local body = {surface={find_entities_filtered=function() return machines end}, force={}}
package.loaded["script.body"]={get=function() return body end, with=function(name,fn) assert(name=="brute"); fn() end}
package.loaded["script.hands"]={carrying=function() return 0 end}
package.loaded["script.plan"]={
  status=function() return plan or {state="idle"} end,
  start=function(p) plan=p; p.state="running"; return p end,
  cancel=function() plan.state="cancelled" end}
local brute=dofile("mod/script/brute.lua")
tick(); assert(not plan)
brute.start(); tick()
assert(plan.steps[1]["do"]=="mine" and plan.steps[2].x==1)
plan.state="failed"; plan.error="unreachable ore"; tick()
assert(not brute.status().history[1].success)
brute=dofile("mod/script/brute.lua"); tick()
assert(plan.steps[2].x==2 and brute.status().trials==2)
plan.state="done"; plan.log={{outcome="inserted",detail="8 coal"}}; tick()
assert(brute.status().history[2].detail=="8 coal" and brute.status().history[2].success)
tick(); assert(brute.status().reason)
game.tick=4000; tick(); assert(plan.state=="running")
brute.stop(); assert(plan.state=="cancelled" and not brute.status().enabled)

-- Missing red science with a stocked, empty assembler: choose a recipe,
-- run its inputs, then verify a finished craft before recording success.
defines={inventory={crafter_input=1,lab_input=2}}
local pack="automation-science-pack"
body.force={current_research={research_unit_ingredients={{name=pack}}},
  recipes={[pack]={enabled=true,categories={"crafting"},ingredients={{type="item",name="iron-gear-wheel",amount=1}}}}}
machines={{name="assembling-machine-1",type="assembling-machine",unit_number=6,position={x=5,y=5},
  get_recipe=function() end,energy=1000,prototype={crafting_categories={crafting=true}},products_finished=3}}
package.loaded["script.hands"].carrying=function(_,item) return item=="iron-gear-wheel" and 1 or 0 end
brute.start(); tick(); assert(plan.steps[2].recipe==pack and plan.steps[2].protect_player)
assert(plan.steps[3].item=="iron-gear-wheel" and plan.steps[4].minimum==4)
plan.state="done"; plan.log={{outcome="verified",detail="assembler finished 4 crafts"}}; tick()
local history=brute.status().history
assert(history[#history].success and history[#history].detail=="assembler finished 4 crafts")

-- The previous recipe in a 2.1 furnace carries the prototype plus quality.
body.force={recipes={["iron-plate"]={ingredients={{name="iron-ore",type="item",amount=1}}}}}
machines={{name="stone-furnace",type="furnace",unit_number=12,position={x=1,y=2},
  get_recipe=function() end, previous_recipe={name={name="iron-plate"}},
  get_inventory=function() return inventory end, can_insert=function() return true end}}
tick(); assert(plan.steps[#plan.steps].item=="iron-ore")
brute.stop(); brute.start()

-- A world-query failure pauses this controller; the server tick returns.
local logged
log=function(message) logged=message end
body.surface.find_entities_filtered=function() error("unexpected query failure") end
tick()
assert(not brute.status().enabled and logged:match("unexpected query failure"))
assert(brute.status().reason == logged)
tick()
