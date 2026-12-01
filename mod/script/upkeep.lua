-- Service the machine lines Crew marked out. The plan owns the sequence; this
-- module only reads line state and performs reach-bound machine work.
local Body = require("script.body")
local Hands = require("script.hands")
local Works = require("script.works")

local Upkeep = {}

local function distance(a, b)
  return math.sqrt((a.x - b.x)^2 + (a.y - b.y)^2)
end

local function at(body, name, position)
  return body.surface.find_entities_filtered{name = name, position = position,
    radius = 0.35, force = body.force}[1]
end

local function nearest_resource(body, position)
  local best, gap
  for _, name in ipairs({"iron-ore", "copper-ore", "coal", "stone"}) do
    for _, tile in ipairs(body.surface.find_entities_filtered{name = name, position = position, radius = 256}) do
      local away = distance(tile.position, position)
      if not gap or away < gap then best, gap = name, away end
    end
  end
  return best
end

local function lines_near_science(body)
  storage.crew.upkeep_lines = storage.crew.upkeep_lines or {}
  local lines = storage.crew.upkeep_lines
  -- Older saves predate line records. A burner drill beside a belt and near a
  -- science assembler is enough to recover the line without touching distant
  -- player machinery.
  for _, assembler in ipairs(body.surface.find_entities_filtered{type = "assembling-machine", force = body.force}) do
    local recipe = assembler.get_recipe()
    if recipe and recipe.name:find("science%-pack$") then
      for _, drill in ipairs(body.surface.find_entities_filtered{name = "burner-mining-drill",
        position = assembler.position, radius = 256, force = body.force}) do
        local known = false
        for _, line in ipairs(lines) do
          if distance(line.position, drill.position) < 0.5 then known = true break end
        end
        if not known then
          local belt = {x = drill.position.x - 0.5, y = drill.position.y - 1.5}
          if at(body, "transport-belt", belt) then
            local resource = nearest_resource(body, drill.position)
            if resource then lines[#lines + 1] = {position = {x = drill.position.x, y = drill.position.y},
              lane = belt, resource = resource} end
          end
        end
      end
    end
  end
  return lines
end

function Upkeep.scan(body, plan)
  local lines = lines_near_science(body)
  for _, line in ipairs(lines) do
    local drill = at(body, "burner-mining-drill", line.position)
    if drill and at(body, "transport-belt", line.lane)
      and drill.status == defines.entity_status.no_minable_resources then
      if not line.resource then return "error", nil, "cannot identify the depleted drill's ore" end
      return "repair", {line = line, drill = drill}, line.resource .. " drill depleted"
    end
  end
  for _, line in ipairs(lines) do
    local drill = at(body, "burner-mining-drill", line.position)
    local fuel = drill and drill.get_fuel_inventory()
    if drill and (drill.status == defines.entity_status.no_fuel
      or fuel and fuel.get_item_count("coal") < 5) then
      return "fuel", drill, "burner drill out of fuel"
    end
  end
  local visited = {}
  for _, line in ipairs(lines) do
    for _, machine in ipairs(body.surface.find_entities_filtered{type = {"furnace", "boiler"},
      position = line.target or line.position, radius = line.target and 32 or 24, force = body.force}) do
      if not visited[machine.unit_number] then
        visited[machine.unit_number] = true
        local fuel = machine.get_fuel_inventory()
        if fuel and fuel.get_item_count("coal") < 5 then
          return "fuel", machine, machine.name .. " needs fuel"
        end
      end
    end
  end
  plan.upkeep_collected = plan.upkeep_collected or {}
  for _, machine in ipairs(body.surface.find_entities_filtered{type = "assembling-machine", force = body.force}) do
    local recipe = machine.get_recipe()
    if recipe and recipe.name:find("science%-pack$") and not plan.upkeep_collected[machine.unit_number] then
      local output = machine.get_output_inventory()
      if output and output.get_item_count(recipe.name) > 0 then
        return "collect", {machine = machine, item = recipe.name}, recipe.name .. " ready to collect"
      end
    end
  end
  return "none", nil, "all recorded lines running"
end

function Upkeep.collect(body, target)
  local machine = target.machine
  if not (machine and machine.valid) then return "done", "science assembler is gone" end
  if not Hands.within_reach(body, machine.position) then
    Body.walk_to(machine.position)
    return "working"
  end
  Body.halt()
  local taken, err, moved = Hands.take(body, {entity = machine, item = target.item, count = 50})
  if not taken then return "error", err end
  return "done", string.format("collected %d %s", moved, target.item)
end

function Upkeep.finish(body, repair, state)
  local old = repair.drill
  local new = at(body, "electric-mining-drill", state.position)
  if not new then return "error", "replacement electric drill was not built" end
  if new.status == defines.entity_status.no_power then return "error", "replacement electric drill has no power" end
  for _, point in ipairs(state.path) do
    if not at(body, "transport-belt", point) then return "error", "replacement belt route is incomplete" end
  end
  if not (old and old.valid) then
    repair.line.position = state.position
    return "done", "old burner drill already gone"
  end
  if not Hands.within_reach(body, old.position) then
    Body.walk_to(old.position)
    return "working"
  end
  Body.halt()
  if not state.mine_at then
    state.mine_at = game.tick + Hands.mining_ticks(old)
    Body.sign("removing depleted burner drill")
    return "working"
  end
  if game.tick < state.mine_at then return "working" end
  if not old.mine{inventory = body.get_main_inventory(), raise_destroyed = true} then
    return "error", "the game refused to mine the depleted burner drill"
  end
  repair.line.position = state.position
  repair.line.lane = state.output
  Body.sign(nil)
  return "done", "electric drill feeds the old belt; depleted burner drill recovered"
end

return Upkeep
