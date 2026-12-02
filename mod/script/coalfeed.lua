-- Repair the fuel supply of existing steam blocks. The planner only chooses a
-- boiler and marks ghosts; all items are made and all ghosts built by Plan.
local Works = require("script.works")

local Coalfeed = {}

local function distance2(a, b)
  return (a.x - b.x) ^ 2 + (a.y - b.y) ^ 2
end

local function feeding_inserter(body, boiler)
  for _, arm in ipairs(body.surface.find_entities_filtered{
    type = "inserter", position = boiler.position, radius = 5, force = body.force,
  }) do
    if arm.drop_target == boiler
      and body.surface.count_entities_filtered{
        type = "transport-belt", position = arm.pickup_position, radius = 0.55,
        force = body.force,
      } > 0 then
      return arm
    end
  end
end

local function source_pole(body, boiler)
  local engines = body.surface.find_entities_filtered{
    name = "steam-engine", position = boiler.position, radius = 32, force = body.force,
  }
  local poles = body.surface.find_entities_filtered{
    type = "electric-pole", position = boiler.position, radius = 96, force = body.force,
  }
  local best, gap
  for _, engine in ipairs(engines) do
    if engine.electric_network_id then
      for _, pole in ipairs(poles) do
        if pole.electric_network_id == engine.electric_network_id then
          local d = distance2(pole.position, boiler.position)
          if not gap or d < gap then best, gap = pole, d end
        end
      end
    end
  end
  return best
end

local function target(body, radius)
  local boilers = body.surface.find_entities_filtered{
    name = "boiler", position = body.position, radius = radius, force = body.force,
  }
  table.sort(boilers, function(a, b)
    return distance2(a.position, body.position) < distance2(b.position, body.position)
  end)
  for _, boiler in ipairs(boilers) do
    if not feeding_inserter(body, boiler) then return boiler end
  end
end

-- Returns "planned", "done", or nil plus an explanation. The caller advances
-- on the first two results and fails on nil. A later scan handles the next boiler.
function Coalfeed.scan(body, plan, step)
  local boiler = target(body, tonumber(step.radius) or 256)
  if not boiler then return "done", "every nearby boiler has a belt-fed inserter" end
  local pole = source_pole(body, boiler)
  if not pole then return nil, "no pole on this boiler's steam network" end

  -- The ore search is relative to this boiler, not to Crew's current position.
  local search = {surface = body.surface, force = body.force, position = boiler.position}
  local found, err = Works.find_resource(search, "coal", tonumber(step.reach) or 256)
  if not found then return nil, err end
  local row
  row, err = Works.drill_row(body, {
    patch = found.centre, resource = "coal", count = tonumber(step.drills) or 2,
    pole = step.pole or "medium-electric-pole", lane_belts = true,
  })
  if not row then return nil, err end
  if row.drills < 2 then return nil, "the nearest coal patch has room for only one electric drill" end

  local route
  route, err = Works.belt_line(body, {
    from = row.lane.out, target = boiler, limit = tonumber(step.belt_limit) or 256,
    belt = "transport-belt", inserter = "inserter",
  })
  if not route then return nil, err end
  -- Confirm the route marked its receiving inserter. belt_line already faces
  -- that inserter into the boiler; rotating it reverses pickup and drop.
  local entry, entry_gap
  for _, candidate in ipairs(body.surface.find_entities_filtered{
    name = "entity-ghost", position = boiler.position, radius = 4, force = body.force,
  }) do
    if candidate.ghost_name == "inserter" then
      local gap = distance2(candidate.position, boiler.position)
      if not entry_gap or gap < entry_gap then entry, entry_gap = candidate, gap end
    end
  end
  if not entry then return nil, "belt route did not mark a boiler inserter" end
  local run = Works.pole_line(body, {
    from = pole.position, to = row.poles[1] or row.machines[1],
    pole = step.pole or "medium-electric-pole", spacing = 4, reach = 7,
  })
  if run.poles == 0 and distance2(pole.position, row.poles[1] or row.machines[1]) > 7 ^ 2 then
    return nil, "could not mark a pole run from steam to the coal drills"
  end

  local key = tostring(boiler.unit_number)
  plan.coalfeed_target = {unit_number = boiler.unit_number,
    position = {x = boiler.position.x, y = boiler.position.y},
    drills = row.machines}
  plan.anchor = plan.coalfeed_target.position
  plan.site = nil
  plan.marks = plan.marks or {}
  plan.marks.coalfeed_boiler = plan.coalfeed_target.position
  local lane_belts = math.floor(row.lane.to.x - row.lane.from.x + 1)
  local additions = {
    {["do"] = "make", item = "electric-mining-drill", count = row.drills, radius = 512},
    {["do"] = "make", item = "transport-belt", count = lane_belts + route.belts, radius = 512},
    {["do"] = "make", item = "inserter", count = 1, radius = 512},
    {["do"] = "make", item = step.pole or "medium-electric-pole", count = #row.poles + run.poles, radius = 512},
    {["do"] = "build_ghosts", search = tonumber(step.radius) or 256},
  }
  -- The boiler can run out while Crew builds. Check fuel at insertion time;
  -- fuel_all skips the hand top-up if even one coal remains.
  additions[#additions + 1] = {["do"] = "mine", resource = "coal", amount = 5, radius = 512}
  additions[#additions + 1] = {["do"] = "fuel_all", item = "coal", count = 5,
    minimum = 1, targets = {{at = "coalfeed_boiler", name = "boiler"}}}
  additions[#additions + 1] = {["do"] = "power_link", radius = tonumber(step.radius) or 256,
    types = {"mining-drill", "inserter"}}
  additions[#additions + 1] = {["do"] = "coal_feed_verify", ticks = tonumber(step.verify_ticks) or (3600 + 40 * (lane_belts + route.belts)),
    radius = tonumber(step.radius) or 256}
  additions[#additions + 1] = {["do"] = "coal_feed_scan", radius = step.radius, reach = step.reach,
    drills = step.drills, pole = step.pole, belt_limit = step.belt_limit,
    verify_ticks = step.verify_ticks}
  for index, add in ipairs(additions) do
    table.insert(plan.steps, plan.index + index, add)
  end
  return "planned", string.format("boiler %s: %d drills, %d belts, %d poles",
    key, row.drills, lane_belts + route.belts, #row.poles + run.poles)
end

-- Wait until the belt has delivered coal after construction, then require the
-- drills and steam engine to be on the same electric network. No hand insertion
-- happens in this module or in the spliced steps.
function Coalfeed.verify(body, plan, step)
  local chosen = plan.coalfeed_target
  if not chosen then return nil, "no coal-feed boiler was selected" end
  local boiler
  for _, candidate in ipairs(body.surface.find_entities_filtered{
    name = "boiler", position = chosen.position, radius = 0.5, force = body.force,
  }) do
    if candidate.unit_number == chosen.unit_number then boiler = candidate break end
  end
  if not boiler then return nil, "coal-feed boiler disappeared" end
  local arm = feeding_inserter(body, boiler)
  if not arm then return nil, "boiler has no belt-fed inserter" end
  local fuel = boiler.get_fuel_inventory()
  local count = fuel and fuel.get_item_count("coal") or 0
  local state = plan.coalfeed_verify
  if not state then
    state = {started = game.tick, minimum = count, refilled = false, generated = false}
    plan.coalfeed_verify = state
  end
  local engine_powered = false
  local engine_networks = {}
  for _, engine in ipairs(body.surface.find_entities_filtered{
    name = "steam-engine", position = boiler.position, radius = 32, force = body.force,
  }) do
    if engine.electric_network_id then
      engine_networks[engine.electric_network_id] = true
      if engine.energy_generated_last_tick > 0 then engine_powered = true end
    end
  end
  local powered_drills = 0
  for _, position in ipairs(chosen.drills) do
    local drill = body.surface.find_entities_filtered{
      name = "electric-mining-drill", position = position, radius = 0.5,
      force = body.force, limit = 1,
    }[1]
    if drill and drill.electric_network_id and engine_networks[drill.electric_network_id] then
      powered_drills = powered_drills + 1
    end
  end
  if count > state.minimum then state.refilled = true end
  -- A full boiler stops the arm: holding belt coal while it waits for room is
  -- as good a proof of the feed as a rising count (which an idle grid never shows).
  local held = arm.held_stack and arm.held_stack.valid_for_read and arm.held_stack.count or 0
  local belt_coal = 0
  for _, belt in ipairs(body.surface.find_entities_filtered{
    type = "transport-belt", position = arm.pickup_position, radius = 0.55, force = body.force,
  }) do
    for line = 1, belt.get_max_transport_line_index() do
      belt_coal = belt_coal + belt.get_transport_line(line).get_item_count("coal")
    end
  end
  state.held, state.belt_coal, state.arm_status = held, belt_coal, arm.status
  if arm.status == defines.entity_status.waiting_for_space_in_destination and (held > 0 or belt_coal > 0) then
    state.refilled = true
  end
  if count < state.minimum then state.minimum = count end
  if engine_powered then state.generated = true end
  if state.refilled and state.generated and powered_drills >= 2
    and game.tick - state.started >= 600 then
    plan.coalfeed_verify = nil
    return "done", string.format("boiler refilled by belt; %d powered drills and steam output", powered_drills)
  end
  if game.tick - state.started >= (tonumber(step.ticks) or 1800) then
    return nil, string.format("coal feed unverified: minimum fuel %d, now %d, %d powered drills, engine output %s, arm status %s holding %d, belt coal at pickup %d",
      state.minimum, count, powered_drills, tostring(state.generated), tostring(state.arm_status), state.held or 0, state.belt_coal or 0)
  end
  return "waiting"
end

return Coalfeed
