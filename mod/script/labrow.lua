-- Find the live lab-to-lab chain, then mark exactly one extension as ghosts.
-- Plan remains responsible for crafting, walking, building, and reporting.
local Hands = require("script.hands")

local Labrow = {}

local directions = {
  -- An inserter's direction points at its pickup (2.x: dir north picks up
  -- from y-1, drops at y+1), so a feeder moving packs along +offset faces back.
  {x = 0, y = -1, direction = defines.direction.south},
  {x = 1, y = 0, direction = defines.direction.west},
  {x = 0, y = 1, direction = defines.direction.north},
  {x = -1, y = 0, direction = defines.direction.east},
}

local function at(surface, force, name, position)
  return surface.find_entities_filtered{name = name, position = position, radius = 0.25, force = force}[1]
end

local function find_chain(body, radius)
  local surface, force = body.surface, body.force
  local centre = body.position
  local labs = surface.find_entities_filtered{
    name = "lab", force = force,
    area = {{centre.x - radius, centre.y - radius}, {centre.x + radius, centre.y + radius}},
  }
  local incoming, outgoing = {}, {}
  for _, lab in ipairs(labs) do
    for _, direction in ipairs(directions) do
      local target = {x = lab.position.x + 4 * direction.x, y = lab.position.y + 4 * direction.y}
      local next_lab = at(surface, force, "lab", target)
      if next_lab then
        local midpoint = {x = lab.position.x + 2 * direction.x, y = lab.position.y + 2 * direction.y}
        local inserter = at(surface, force, "inserter", midpoint)
        if inserter and inserter.direction == direction.direction then
          outgoing[lab.unit_number] = {lab = next_lab, direction = direction}
          incoming[next_lab.unit_number] = {lab = lab, direction = direction}
        end
      end
    end
  end
  local best, best_length
  for _, lab in ipairs(labs) do
    if incoming[lab.unit_number] and not outgoing[lab.unit_number] and lab.electric_network_id then
      local length, walk, seen = 1, lab, {}
      while incoming[walk.unit_number] and not seen[walk.unit_number] do
        seen[walk.unit_number] = true
        walk = incoming[walk.unit_number].lab
        length = length + 1
      end
      if not best or length > best_length then best, best_length = lab, length end
    end
  end
  if not best then return nil, "no powered lab-to-lab row end within " .. radius .. " tiles" end
  local chain, walk = {}, best
  while walk do
    chain[#chain + 1] = walk
    local edge = incoming[walk.unit_number]
    walk = edge and edge.lab or nil
  end
  return chain, incoming, outgoing
end

local function clear(body, name, position, direction)
  local area = Hands.footprint(name, position, direction)
  if body.surface.count_entities_filtered{name = "entity-ghost", area = area, force = body.force} > 0 then
    return false
  end
  return body.surface.can_place_entity{
    name = name, position = position, direction = direction, force = body.force,
    build_check_type = defines.build_check_type.manual,
  }
end

function Labrow.locate(body, radius)
  local chain, incoming, outgoing = find_chain(body, radius or 640)
  if not chain then return nil, incoming end
  local function try_site(old, direction)
    if not old.electric_network_id then return nil end
    local site = {
      previous = old.position,
      lab = {x = old.position.x + 4 * direction.x, y = old.position.y + 4 * direction.y},
      inserter = {x = old.position.x + 2 * direction.x, y = old.position.y + 2 * direction.y},
      direction = direction.direction,
      network = old.electric_network_id,
      length = #chain,
    }
    if clear(body, "lab", site.lab, defines.direction.north) and
      clear(body, "inserter", site.inserter, site.direction) then
      return site
    end
  end
  -- The two ends preserve the row shape when possible. Every lab on the row
  -- can also feed a side branch, so blocked ends need not stop expansion.
  local terminal = chain[1]
  local edge = incoming[terminal.unit_number]
  if edge then
    local site = try_site(terminal, edge.direction)
    if site then return site end
  end
  local source = chain[#chain]
  edge = outgoing[source.unit_number]
  if edge then
    for _, direction in ipairs(directions) do
      if direction.x == -edge.direction.x and direction.y == -edge.direction.y then
        local site = try_site(source, direction)
        if site then return site end
      end
    end
  end
  for _, lab in ipairs(chain) do
    for _, direction in ipairs(directions) do
      local site = try_site(lab, direction)
      if site then return site end
    end
  end
  return nil, string.format("lab row blocked: no free lab and feeder site beside the powered row of %d labs", #chain)
end

function Labrow.mark(body, site)
  if not clear(body, "lab", site.lab, defines.direction.north) or
    not clear(body, "inserter", site.inserter, site.direction) then
    return nil, "lab row site became blocked before I could mark it"
  end
  local lab = body.surface.create_entity{
    name = "entity-ghost", inner_name = "lab", position = site.lab,
    direction = defines.direction.north, force = body.force,
  }
  if not lab then return nil, "could not mark the next lab" end
  local feeder = body.surface.create_entity{
    name = "entity-ghost", inner_name = "inserter", position = site.inserter,
    direction = site.direction, force = body.force,
  }
  if not feeder then
    lab.destroy()
    return nil, "could not mark the new lab's feeder inserter"
  end
  return true
end

function Labrow.verify(body, site)
  local old = at(body.surface, body.force, "lab", site.previous)
  local lab = at(body.surface, body.force, "lab", site.lab)
  local feeder = at(body.surface, body.force, "inserter", site.inserter)
  if not lab then return nil, "new lab was not built" end
  if not feeder or feeder.direction ~= site.direction then
    return nil, "new lab has no correctly directed lab-to-lab inserter"
  end
  if not old or not old.electric_network_id or lab.electric_network_id ~= old.electric_network_id then
    return nil, "new lab is not on the fed row's powered network"
  end
  if feeder.electric_network_id ~= old.electric_network_id or
    feeder.status == defines.entity_status.no_power then
    return nil, "new lab's feeder inserter has no power from the fed row"
  end
  if feeder.pickup_target ~= old or feeder.drop_target ~= lab then
    return nil, "new lab's feeder does not pick up from the fed lab and drop into the new lab"
  end
  local packs = lab.get_item_count("automation-science-pack") + lab.get_item_count("logistic-science-pack")
  return string.format("new lab and its lab-to-lab feeder powered and connected (packs now: %d)", packs)
end

return Labrow
