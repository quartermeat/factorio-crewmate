-- Find the live lab-to-lab chain, then mark exactly one extension as ghosts.
-- Plan remains responsible for crafting, walking, building, and reporting.
local Hands = require("script.hands")

local Labrow = {}

local directions = {
  {x = 0, y = -1, direction = defines.direction.north},
  {x = 1, y = 0, direction = defines.direction.east},
  {x = 0, y = 1, direction = defines.direction.south},
  {x = -1, y = 0, direction = defines.direction.west},
}

local function at(surface, force, name, position)
  return surface.find_entities_filtered{name = name, position = position, radius = 0.25, force = force}[1]
end

local function find_end(body, radius)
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
  local edge = incoming[best.unit_number]
  local direction = edge.direction
  return {
    previous = best.position,
    lab = {x = best.position.x + 4 * direction.x, y = best.position.y + 4 * direction.y},
    inserter = {x = best.position.x + 2 * direction.x, y = best.position.y + 2 * direction.y},
    direction = direction.direction,
    network = best.electric_network_id,
    length = best_length,
  }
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
  local site, err = find_end(body, radius or 640)
  if not site then return nil, err end
  if not clear(body, "lab", site.lab, defines.direction.north) then
    return nil, string.format("lab row blocked: cannot place a lab at %.1f,%.1f", site.lab.x, site.lab.y)
  end
  if not clear(body, "inserter", site.inserter, site.direction) then
    return nil, string.format("lab row blocked: cannot place its feeder inserter at %.1f,%.1f", site.inserter.x, site.inserter.y)
  end
  return site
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
  local packs = lab.get_item_count("automation-science-pack") + lab.get_item_count("logistic-science-pack")
  return string.format("new lab powered and fed from the previous lab (packs now: %d)", packs)
end

return Labrow
