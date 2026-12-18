-- Try physical supply routes. Each trial ends with a measured item transfer or
-- inventory gain. A failed source/target pair yields to the next alternative.
local Body = require("script.body")
local Hands = require("script.hands")
local Plan = require("script.plan")
local Brute = {}
local RADIUS, BATCH, LIMIT = 160, 8, 64
local PERIOD, TIMEOUT = 137, 60 * 120
local raw = {coal = true, ["iron-ore"] = true, ["copper-ore"] = true, stone = true}

local function state()
  storage.brute_search = storage.brute_search or {enabled = false, trials = 0, history = {}}
  return storage.brute_search
end

-- Search the current research ingredient tree for producible missing items.
-- Only plan item recipes with stocked inputs. A free machine must be powered
-- and untouched by players. Existing production recipes are never reassigned.
local function production_routes(body, machines, routes)
  local tech = body.force.current_research
  if not tech then return end
  local making, idle = {}, {}
  for _,m in ipairs(machines) do
    if m.type == "assembling-machine" then
      local recipe = m.get_recipe()
      if recipe then making[recipe.name] = true
      elseif not m.last_user and m.energy > 0 then idle[#idle+1] = m end
    end
  end
  local function source(steps,item,count)
    local missing = count - Hands.carrying(body,item)
    if missing <= 0 then return true end
    for _,m in ipairs(machines) do
      if m.type == "assembling-machine" or m.type == "furnace" then
        local output = m.get_output_inventory()
        if output and output.get_item_count(item) >= missing then
          steps[#steps+1] = {["do"]="find_machine", entity=m.name, unit_number=m.unit_number, as="supply", radius=RADIUS}
          steps[#steps+1] = {["do"]="take", from=m.name, at="supply", item=item, count=missing, wait_ticks=120}
          return true
        end
      end
    end
    return false
  end
  local function supports(machine, recipe)
    for _, category in pairs(recipe.categories) do
      if machine.crafting_categories[category] then return true end
    end
    return false
  end
  local visited, nodes = {}, 0
  local function search(item,depth)
    if depth>4 or nodes>=24 or visited[item] then return end
    visited[item]=true
    nodes=nodes+1
    local recipe=body.force.recipes[item]
    if not recipe or not recipe.enabled or making[item] then return end
    local inputs,ready={},true
    for _,i in ipairs(recipe.ingredients) do
      if i.type~="item" then return end
      if not source(inputs,i.name,i.amount) then
        ready=false
        search(i.name,depth+1)
      end
    end
    if not ready then return end
    for _,m in ipairs(idle) do
      if supports(m.prototype, recipe) then
        local steps={ {["do"]="find_machine",entity=m.name,unit_number=m.unit_number,as="station",radius=RADIUS} }
        for _,step in ipairs(inputs) do steps[#steps+1]=step end
        steps[#steps+1]={["do"]="set_recipe",entity=m.name,at="station",recipe=item,protect_player=true,unit_number=m.unit_number}
        for _,i in ipairs(recipe.ingredients) do
          steps[#steps+1]={["do"]="insert",into=m.name,at="station",item=i.name,count=i.amount}
        end
        steps[#steps+1]={["do"]="check_products",entity=m.name,at="station",minimum=m.products_finished+1,ticks=2400}
        routes[#routes+1]={key="make/"..m.unit_number.."/"..item,priority=depth,steps=steps,outcome="verified"}
      end
    end
    if #idle == 0 and supports(prototypes.entity["assembling-machine-1"], recipe) then
      local steps={}
      if not source(steps,"assembling-machine-1",1) then return end
      local poles=body.surface.find_entities_filtered{position=body.position,radius=RADIUS,force=body.force,type="electric-pole",limit=8}
      for _,pole in ipairs(poles) do
        if pole.electric_network_id then
          local spot=Hands.free_spot(body,"assembling-machine-1",defines.direction.north,pole.position)
          if spot and math.max(math.abs(spot.x-pole.position.x), math.abs(spot.y-pole.position.y)) <= pole.prototype.get_supply_area_distance(pole.quality)+1 then
            local build={}
            for _,step in ipairs(steps) do build[#build+1]=step end
            build[#build+1]={["do"]="place",entity="assembling-machine-1",x=spot.x,y=spot.y}
            routes[#routes+1]={key="build/"..pole.unit_number,priority=depth+1,steps=build,outcome="placed"}
          end
        end
      end
    end
  end
  for _,pack in ipairs(tech.research_unit_ingredients) do search(pack.name,0) end
end

local function choices(body, s)
  local machines = body.surface.find_entities_filtered{force = body.force, position = body.position,
    radius = RADIUS, type = {"lab", "boiler", "assembling-machine", "furnace", "mining-drill"}, limit = LIMIT}
  table.sort(machines, function(a,b) return a.unit_number < b.unit_number end)
  local routes, research = {}, body.force.current_research
  local function add(machine, item, priority, inventory)
    if not inventory or inventory.get_item_count(item) >= BATCH or not machine.can_insert{name=item,count=1} then return end
    local function route(source, steps, rank)
      steps[#steps+1] = {["do"]="insert", into=machine.name, item=item, count=BATCH,
        x=machine.position.x, y=machine.position.y}
      routes[#routes+1] = {key=machine.unit_number.."/"..item.."/"..source, steps=steps, item=item, priority=rank}
    end
    if Hands.carrying(body,item) > 0 then route("pocket", {}, priority); return end
    for _, producer in ipairs(machines) do
      if producer.unit_number ~= machine.unit_number and (producer.type == "assembling-machine" or producer.type == "furnace") then
        local output = producer.get_output_inventory()
        if output and output.get_item_count(item) > 0 then
          route(producer.unit_number, {
            {["do"]="find_machine", entity=producer.name, unit_number=producer.unit_number, as="source", radius=RADIUS},
            {["do"]="take", from=producer.name, at="source", item=item, count=BATCH, wait_ticks=120}
          }, priority+1)
        end
      end
    end
    if raw[item] then
      route("patch", {{["do"]="mine", resource=item, item=item, amount=BATCH, radius=RADIUS}}, priority+2)
    end
  end
  for _, m in ipairs(machines) do
    if m.type == "lab" and research then
      for _,pack in pairs(research.research_unit_ingredients) do
        add(m,pack.name,1,m.get_inventory(defines.inventory.lab_input))
      end
    elseif m.type == "assembling-machine" or m.type == "furnace" then
      local recipe = m.get_recipe()
      if not recipe and m.type == "furnace" and m.previous_recipe then
        -- Factorio 2.1 stores a recipe prototype in the quality pair.
        local previous = m.previous_recipe.name
        recipe = body.force.recipes[type(previous) == "string" and previous or previous.name]
      end
      if recipe then
        for _,ingredient in pairs(recipe.ingredients) do
          if ingredient.type == "item" then add(m,ingredient.name,3,m.get_inventory(
            defines.inventory.crafter_input)) end
        end
      elseif m.type == "furnace" and not m.previous_recipe then
        add(m,"iron-ore",4,m.get_inventory(defines.inventory.crafter_input))
      end
    end
    if m.burner then add(m,"coal",2,m.get_fuel_inventory()) end
  end
  -- Cool down completed routes briefly and failed routes longer. Recent
  -- history is bounded and persisted in the save, including across restarts.
  production_routes(body,machines,routes)
  local last = {}
  for _,entry in ipairs(s.history) do last[entry.key] = entry end
  table.sort(routes,function(a,b)
    if a.priority ~= b.priority then return a.priority < b.priority end
    return a.key < b.key
  end)
  for _,r in ipairs(routes) do
    local prev = last[r.key]
    if not prev or game.tick-prev.tick >= (prev.success and 600 or 3600) then return r end
  end
end

local function finish(s,success,detail)
  s.history[#s.history+1] = {key=s.active.key,tick=game.tick,success=success,detail=detail}
  if #s.history > 32 then table.remove(s.history,1) end
  s.active=nil
end

local function advance()
  local s, body = state(), Body.get()
  if not body then s.reason="waiting for respawn"; return end
  local plan = Plan.status()
  if s.active then
    if plan.state == "running" and plan.name == s.active.name then
      if game.tick - s.active.tick < TIMEOUT then return end
      Plan.cancel()
      finish(s,false,"trial timed out")
    else
      local delivered
      if plan.name == s.active.name and plan.state == "done" then
        for _,event in ipairs(plan.log or {}) do
          if event.outcome == (s.active.outcome or "inserted") then delivered=event.detail end
        end
      end
      finish(s,delivered ~= nil,delivered or plan.error or "trial interrupted")
    end
    return
  end
  if plan.state == "running" then s.reason="waiting for current Brute plan"; return end
  local route = choices(body,s)
  if not route then s.reason="no eligible supply route; check nearby recipes, stock, fuel and recent trials"; return end
  s.trials=s.trials+1
  local name="Brute trial "..s.trials
  s.active={key=route.key,tick=game.tick,name=name,outcome=route.outcome}
  s.reason=nil
  local started,err=Plan.start{name=name,steps=route.steps,automatic=true}
  if not started then finish(s,false,err) end
end

function Brute.status() return state() end
function Brute.start()
  state().enabled=true
  return state()
end
function Brute.stop()
  local s,plan=state(),Plan.status()
  if s.active then
    if plan.name == s.active.name and plan.state == "running" then Plan.cancel() end
    finish(s,false,"stopped by owner")
  end
  s.enabled=false
  return s
end

script.on_nth_tick(PERIOD,function()
  local s = storage.brute_search
  if not s or not s.enabled then return end
  local ok, err = pcall(Body.with, "brute", advance)
  if not ok then
    s.enabled = false
    s.reason = "trial controller paused: " .. tostring(err)
    log(s.reason)
  end
end)
return Brute
