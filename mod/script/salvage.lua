-- Empty a crash-site wreck before clearing it. The plan owns the search state;
-- this module owns the physical work, one reachable entity at a time.
local Body = require("script.body")
local Hands = require("script.hands")

local Salvage = {}
local STUCK_TICKS = 60 * 15

local function distance(a, b)
  return math.sqrt((a.x - b.x) ^ 2 + (a.y - b.y) ^ 2)
end

local function edge(body, entity)
  local box = entity.selection_box
  local x = math.max(box.left_top.x, math.min(body.position.x, box.right_bottom.x))
  local y = math.max(box.left_top.y, math.min(body.position.y, box.right_bottom.y))
  return {x = x, y = y}
end

local function contents(entity)
  if entity.type ~= "container" then return nil end
  return entity.get_inventory(defines.inventory.chest)
end

local function mineable(entity)
  local properties = entity.prototype.mineable_properties
  return properties and properties.mining_time ~= nil
end

local function wanted(entity)
  local inventory = contents(entity)
  return (inventory and not inventory.is_empty()) or mineable(entity)
end

local function target(body, state)
  local centre = state.centre
  local radius = state.radius
  local nearby = body.surface.find_entities_filtered
  {area = {{centre.x - radius, centre.y - radius}, {centre.x + radius, centre.y + radius}}}
  local candidates = {}
  for _, entity in ipairs(nearby) do
    if entity.valid and entity.name:sub(1, 11) == "crash-site-" and wanted(entity)
      and not state.skipped[entity.unit_number or entity.name] then
      candidates[#candidates + 1] = entity
    end
  end
  table.sort(candidates, function(a, b)
    local da, db = distance(body.position, edge(body, a)), distance(body.position, edge(body, b))
    if da == db then return (a.unit_number or 0) < (b.unit_number or 0) end
    return da < db
  end)
  return candidates[1]
end

local function describe(entity)
  return string.format("%s at %.1f,%.1f", entity.name, entity.position.x, entity.position.y)
end

local function skip(body, state, entity, reason)
  Body.halt()
  Hands.stop_mining(body)
  Body.sign(nil)
  state.skipped[entity.unit_number or entity.name] = true
  state.entity, state.next_mine, state.best_gap, state.last_progress = nil, nil, nil, nil
  return "skipped", describe(entity) .. ": " .. reason
end

-- Returns "working", "taken", "mined", "skipped", or "done" and a log detail.
function Salvage.tick(body, plan, step)
  local state = plan.salvage
  if not state then
    local radius = tonumber(step.radius) or 64
    if radius <= 0 or radius > 512 then return "error", "salvage radius must be 1..512" end
    state = {centre = {x = body.position.x, y = body.position.y}, radius = radius, skipped = {}, count = 0}
    plan.salvage = state
    return "started", string.format("searching within %.0f tiles", radius)
  end

  local entity = state.entity
  if not (entity and entity.valid and wanted(entity)) then
    entity = target(body, state)
    state.entity, state.best_gap, state.last_progress, state.next_mine = entity, nil, game.tick, nil
  end
  if not entity then
    Body.halt()
    Hands.stop_mining(body)
    Body.sign(nil)
    return "done", string.format("salvaged %d wrecks; skipped %d", state.count, state.skipped_count or 0)
  end

  local touch = edge(body, entity)
  local reach = math.min(body.build_distance, body.resource_reach_distance)
  if distance(body.position, touch) > reach then
    local gap = distance(body.position, touch)
    if not state.best_gap or gap < state.best_gap - 0.5 then
      state.best_gap, state.last_progress = gap, game.tick
      plan.step_started = game.tick
    elseif game.tick - (state.last_progress or game.tick) > STUCK_TICKS then
      state.skipped_count = (state.skipped_count or 0) + 1
      return skip(body, state, entity, "could not get within reach")
    end
    Body.sign("salvaging " .. entity.name)
    -- A character cannot stand at the spaceship's centre. Aim near the closest
    -- edge and let the engine choose a clear character position there.
    local spot = body.surface.find_non_colliding_position("character", touch, 8, 0.5)
    Body.walk_to(spot or touch, 1)
    return "working"
  end

  Body.halt()
  local source = contents(entity)
  if source and not source.is_empty() then
    local carried = body.get_main_inventory()
    if not carried then return skip(body, state, entity, "Crew has no inventory") end
    local moved = {}
    for _, stack in ipairs(source.get_contents()) do
      local count = carried.insert{name = stack.name, count = stack.count, quality = stack.quality}
      if count > 0 then
        source.remove{name = stack.name, count = count, quality = stack.quality}
        moved[#moved + 1] = string.format("%d %s", count, stack.name)
      end
    end
    if #moved > 0 then
      plan.step_started = game.tick
      return "taken", describe(entity) .. ": " .. table.concat(moved, ", ")
    end
    state.skipped_count = (state.skipped_count or 0) + 1
    return skip(body, state, entity, "pockets full; contents remain")
  end

  if mineable(entity) then
    if not state.next_mine then
      state.next_mine = game.tick + Hands.mining_ticks(entity)
      Body.sign("mining " .. entity.name)
      return "working"
    end
    if game.tick < state.next_mine then return "working" end
    local label = describe(entity)
    -- Mining products go into Crew's real inventory; empty-product wrecks still
    -- use the engine's mine operation, which can refuse to clear them.
    if not entity.mine{inventory = body.get_main_inventory(), raise_destroyed = true} then
      state.skipped_count = (state.skipped_count or 0) + 1
      return skip(body, state, entity, "the game refused to mine it")
    end
    state.count = state.count + 1
    state.entity, state.next_mine = nil, nil
    plan.step_started = game.tick
    Body.sign(nil)
    return "mined", label
  end
  state.entity = nil
  return "working"
end

return Salvage
