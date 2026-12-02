-- The parts of a directive that no blueprint can hold still for: where the coal
-- is, how many drills fit on it, and how long the belt and pole runs have to be
-- to join two things the map put wherever it liked.
--
-- Everything here only marks out ghosts. Building them is still the body's job,
-- item by item, which is what keeps the result honest.

local Hands = require("script.hands")

local Works = {}

local function tile_centre(value)
  return math.floor(value) + 0.5
end

local ore_under

-- can_place_entity ignores ghosts, so two steps marking out work in the same
-- place both succeed and then whichever gets built first blocks the other. Check
-- the footprint for existing ghosts as well.
local function footprint(name, position, direction)
  local prototype = prototypes.entity[name]
  local width, height = 1, 1
  if prototype then width, height = prototype.tile_width, prototype.tile_height end
  if direction == defines.direction.east or direction == defines.direction.west then
    width, height = height, width
  end
  return
  {
    {position.x - width / 2 + 0.01, position.y - height / 2 + 0.01},
    {position.x + width / 2 - 0.01, position.y + height / 2 - 0.01},
  }
end

local function ghost(surface, force, name, position, direction)
  direction = direction or defines.direction.north
  if not surface.can_place_entity
  {
    name = name, position = position, direction = direction,
    force = force, build_check_type = defines.build_check_type.manual,
  } then
    return nil
  end
  if surface.count_entities_filtered{name = "entity-ghost", area = footprint(name, position, direction)} > 0 then
    return nil
  end
  return surface.create_entity
  {
    name = "entity-ghost", inner_name = name, position = position,
    direction = direction or defines.direction.north, force = force,
  }
end

-- Route a replacement drill's output into a belt that is already carrying the
-- line. The existing belt is the destination, not another ghost to build.
local function belt_join(body, from, target, limit)
  local surface, force = body.surface, body.force
  local receiving = surface.find_entities_filtered{name = "transport-belt", position = target,
    radius = 0.2, force = force}[1]
  if not receiving then return nil end
  local function key(p) return string.format("%.1f,%.1f", p.x, p.y) end
  local function free(p)
    return surface.can_place_entity{name = "transport-belt", position = p, force = force,
      build_check_type = defines.build_check_type.manual}
      and surface.count_entities_filtered{name = "entity-ghost", area = footprint("transport-belt", p)} == 0
  end
  if not free(from) then return nil end
  local queue, head = {{x = from.x, y = from.y}}, 1
  local seen, previous = {[key(from)] = true}, {}
  local moves = {{x = 1, y = 0}, {x = -1, y = 0}, {x = 0, y = 1}, {x = 0, y = -1}}
  while head <= #queue and head <= 12000 do
    local at = queue[head]
    head = head + 1
    local head_on = (receiving.direction == defines.direction.north and at.y == target.y - 1 and at.x == target.x)
      or (receiving.direction == defines.direction.south and at.y == target.y + 1 and at.x == target.x)
      or (receiving.direction == defines.direction.east and at.x == target.x + 1 and at.y == target.y)
      or (receiving.direction == defines.direction.west and at.x == target.x - 1 and at.y == target.y)
    if math.abs(at.x - target.x) + math.abs(at.y - target.y) == 1 and not head_on then
      local path = {at}
      while previous[key(path[1])] do table.insert(path, 1, previous[key(path[1])]) end
      return path
    end
    if (at.steps or 0) < limit then
      for _, move in ipairs(moves) do
        local next = {x = at.x + move.x, y = at.y + move.y, steps = (at.steps or 0) + 1}
        local id = key(next)
        if not seen[id] and math.abs(next.x - target.x) + math.abs(next.y - target.y) <= limit
          and free(next) then
          seen[id], previous[id] = true, at
          queue[#queue + 1] = next
        end
      end
    end
  end
end

function Works.replacement_drill(body, resource, old, belt, radius)
  local surface, force = body.surface, body.force
  if surface.count_entities_filtered{name = "transport-belt", position = belt, radius = 0.2, force = force} == 0 then
    return nil, "the old line's receiving belt is missing"
  end
  local ore = surface.find_entities_filtered{name = resource, position = old, radius = radius or 256}
  table.sort(ore, function(a, b)
    local da = (a.position.x - old.x)^2 + (a.position.y - old.y)^2
    local db = (b.position.x - old.x)^2 + (b.position.y - old.y)^2
    if da == db then return a.position.x < b.position.x end
    return da < db
  end)
  local tried = {}
  for index = 1, math.min(#ore, 80) do
    local tile = ore[index].position
    for _, move in ipairs({{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}}) do
      local at = {x = tile_centre(tile.x) + move[1], y = tile_centre(tile.y) + move[2]}
      local id = string.format("%.1f,%.1f", at.x, at.y)
      if not tried[id] then
        tried[id] = true
        local output = {x = at.x, y = at.y - 2}
        if ore_under(surface, resource, at) > 0 and surface.can_place_entity{
          name = "electric-mining-drill", position = at, direction = defines.direction.north,
          force = force, build_check_type = defines.build_check_type.manual,
        } and surface.count_entities_filtered{name = "entity-ghost", area = footprint("electric-mining-drill", at)} == 0 then
          local path = belt_join(body, output, belt, 120)
          if path then
            local drill = ghost(surface, force, "electric-mining-drill", at, defines.direction.north)
            if drill then
              local placed = {drill}
              local built = true
              for n, point in ipairs(path) do
                local next = path[n + 1] or belt
                local direction = next.x > point.x and defines.direction.east
                  or next.x < point.x and defines.direction.west
                  or next.y > point.y and defines.direction.south or defines.direction.north
                local segment = ghost(surface, force, "transport-belt", point, direction)
                if not segment then built = false break end
                placed[#placed + 1] = segment
              end
              if built then return {position = at, output = output, belt = belt, path = path, belts = #path} end
              for _, piece in ipairs(placed) do if piece.valid then piece.destroy() end end
            end
          end
        end
      end
    end
  end
  return nil, string.format("no live %s tile has room and a belt route to the old line", resource)
end

-- The nearest patch of something. Searched in widening rings rather than one big
-- sweep: find_entities_filtered with a limit returns whatever it comes across
-- first, not the closest, so a wide search can walk straight past the patch you
-- are standing on.
-- `what` is a prototype name for ore, or a type such as "tree" when the thing
-- being looked for comes in a hundred different named varieties.
function Works.find_resource(body, what, radius, kind, origin)
  local surface = body.surface
  local reach = radius or 128
  origin = origin or body.position
  local found

  local rings = {8, 16, 32, 64, 128, 192, 256, 384, 512}
  for _, ring in ipairs(rings) do
    if ring <= reach then
      local filter = {position = origin, radius = ring}
      if kind == "type" then filter.type = what else filter.name = what end
      local candidates = surface.find_entities_filtered(filter)
      if #candidates > 0 then
        found = candidates
        break
      end
    end
  end
  -- One last look at exactly the distance asked for, so an odd reach is not
  -- rounded down to the ring below it.
  if not found then
    local filter = {position = origin, radius = reach}
    if kind == "type" then filter.type = what else filter.name = what end
    local candidates = surface.find_entities_filtered(filter)
    if #candidates > 0 then found = candidates end
  end

  if not found then
    -- Say what is actually out there. Nothing within reach usually means the map
    -- beyond it has never been generated, and no amount of searching finds ore in
    -- chunks that do not exist yet.
    local wider = {position = origin, radius = 1000}
    if kind == "type" then wider.type = what else wider.name = what end
    local distant = surface.find_entities_filtered(wider)
    if #distant > 0 then
      local nearest
      for _, entity in pairs(distant) do
        local dx, dy = entity.position.x - origin.x, entity.position.y - origin.y
        local gap = math.sqrt(dx * dx + dy * dy)
        if not nearest or gap < nearest then nearest = gap end
      end
      return nil, string.format("no %s within %d tiles; the nearest I can see is %.0f tiles away -- ask for a bigger reach",
        what, reach, nearest)
    end
    return nil, string.format("no %s within %d tiles, and none anywhere I have seen -- the map that way may not be explored yet",
      what, reach)
  end

  local nearest, nearest_gap
  for _, entity in pairs(found) do
    local dx, dy = entity.position.x - origin.x, entity.position.y - origin.y
    local gap = dx * dx + dy * dy
    if not nearest_gap or gap < nearest_gap then nearest, nearest_gap = entity, gap end
  end

  -- The centre of the patch is worth knowing for laying drills across it; for
  -- walking over and digging, the near edge is the sensible destination.
  local patch = surface.find_entities_filtered
  {
    position = nearest.position, radius = 24,
    name = kind ~= "type" and what or nil,
    type = kind == "type" and what or nil,
  }
  local sum_x, sum_y = 0, 0
  for _, entity in pairs(patch) do
    sum_x, sum_y = sum_x + entity.position.x, sum_y + entity.position.y
  end

  return
  {
    position = {x = nearest.position.x, y = nearest.position.y},
    centre = {x = math.floor(sum_x / #patch) + 0.5, y = math.floor(sum_y / #patch) + 0.5},
    tiles = #patch,
    distance = math.sqrt(nearest_gap),
  }
end

-- The nearest thing worth swinging at, ignoring any the agent has already given
-- up on reaching. Rings again, so a big patch does not mean scanning thousands
-- of tiles every time.
function Works.nearest_minable(body, what, kind, radius, skip)
  local surface = body.surface
  for _, ring in pairs({8, 16, 32, 64, 128, 192, 256}) do
    if ring <= (radius or 128) + 32 then
      local filter = {position = body.position, radius = math.min(ring, radius or 128)}
      if kind == "type" then filter.type = what else filter.name = what end
      local best, best_gap
      for _, candidate in pairs(surface.find_entities_filtered(filter)) do
        local key = string.format("%.1f,%.1f", candidate.position.x, candidate.position.y)
        if not (skip and skip[key]) then
          local dx, dy = candidate.position.x - body.position.x, candidate.position.y - body.position.y
          local gap = dx * dx + dy * dy
          if not best_gap or gap < best_gap then best, best_gap = candidate, gap end
        end
      end
      if best then return best end
    end
  end
end

ore_under = function(surface, name, centre)
  return surface.count_entities_filtered
  {
    name = name,
    area = {{centre.x - 1.5, centre.y - 1.5}, {centre.x + 1.5, centre.y + 1.5}},
  }
end

-- Somewhere an offshore pump would actually go, nearest first. The ghost probe is
-- there because can_place_entity answers for the snapped position rather than the
-- one it was asked about, and a pump sits on half tiles.
local DIRECTION_NAMES = {[0] = "north", [4] = "east", [8] = "south", [12] = "west"}

-- A veto for pump_spots: true only where every piece of the blueprint fits when
-- its anchor entity goes on the spot. Parsing the string once here keeps the
-- search cheap however many shores it has to try. With no usable blueprint there
-- is nothing to veto on, and the pump alone decides as before.
function Works.blueprint_fits(body, blueprint, align)
  if not blueprint then return nil end
  local layout = Hands.blueprint_layout(blueprint)
  if not layout then return nil end
  return function(position, direction)
    local planned = Hands.plan_stamp(body, {
      entities = layout, entity = align or "offshore-pump",
      x = position.x, y = position.y, direction = DIRECTION_NAMES[direction],
    })
    return planned ~= nil
  end
end

-- Reuse the exact layout from an earlier science-block attempt. Already-built
-- machines and matching ghosts keep their places; only missing pieces get new
-- ghosts. This avoids stamping a second block beside a partial first one.
function Works.stamp_resuming(body, blueprint, align, position, facing)
  local entities = Hands.blueprint_layout(blueprint)
  if not entities then return nil, "the factory blueprint will not import" end
  local anchor
  for _, entry in ipairs(entities) do
    if entry.name == align then anchor = entry break end
  end
  if not anchor then return nil, "the factory blueprint has no " .. tostring(align) end
  local directions = {north = defines.direction.north, east = defines.direction.east,
    south = defines.direction.south, west = defines.direction.west}
  local wanted = directions[facing] or defines.direction.north
  local rotation = (wanted - (anchor.direction or defines.direction.north)) % 16
  local function rotated(x, y)
    if rotation == defines.direction.east then return -y, x end
    if rotation == defines.direction.south then return -x, -y end
    if rotation == defines.direction.west then return y, -x end
    return x, y
  end
  local surface, force = body.surface, body.force
  local planned, placed = {}, {}
  local function rollback()
    for _, entity in ipairs(placed) do if entity.valid then entity.destroy() end end
  end
  for _, entry in ipairs(entities) do
    local dx, dy = rotated(entry.position.x - anchor.position.x,
      entry.position.y - anchor.position.y)
    local at = {x = position.x + dx, y = position.y + dy}
    local direction = ((entry.direction or defines.direction.north) + rotation) % 16
    planned[#planned + 1] = {name = entry.name, position = at, direction = direction}
    local existing = surface.find_entities_filtered{name = entry.name, position = at,
      radius = 0.1, force = force}[1]
    local output = entry.name == "underground-belt" and entry.type == "output"
    if existing then
      if existing.direction ~= direction or
          (entry.name == "underground-belt" and (existing.belt_to_ground_type == "output") ~= output) then
        rollback(); return nil, "an existing " .. entry.name .. " faces the wrong way"
      end
    else
      local matching
      for _, candidate in ipairs(surface.find_entities_filtered{name = "entity-ghost",
        position = at, radius = 0.1, force = force}) do
        if candidate.ghost_name == entry.name and candidate.direction == direction and
            (entry.name ~= "underground-belt" or (candidate.belt_to_ground_type == "output") == output) then
          matching = candidate
          break
        end
      end
      if not matching then
        local new_ghost
        if output then
          new_ghost = surface.create_entity{name = "entity-ghost", inner_name = entry.name,
            position = at, direction = (direction + 8) % 16, force = force}
          local horizontal = direction == defines.direction.east or direction == defines.direction.west
          if new_ghost and (not new_ghost.flip{horizontal = horizontal} or
              new_ghost.belt_to_ground_type ~= "output" or new_ghost.direction ~= direction) then
            new_ghost.destroy()
            new_ghost = nil
          end
        else
          new_ghost = ghost(surface, force, entry.name, at, direction)
        end
        if not new_ghost then
          rollback()
          return nil, string.format("factory piece %s is blocked at %.1f,%.1f", entry.name, at.x, at.y)
        end
        placed[#placed + 1] = new_ghost
      end
    end
  end
  return {ghosts = #placed, layout = planned}
end

local PUMP_DIRECTIONS =
{
  defines.direction.north, defines.direction.east,
  defines.direction.south, defines.direction.west,
}

-- `accept(position, direction)` lets the caller veto a spot the pump alone would
-- have taken -- the whole layout built around the pump has to fit too, and only
-- the caller knows what that layout is.
function Works.pump_spots(body, centre, radius, limit, accept)
  local surface, force = body.surface, body.force
  radius = math.min(radius or 64, 160)
  limit = limit or 8
  local spots = {}
  for ring = 1, radius do
    for x = centre.x - ring, centre.x + ring do
      for y = centre.y - ring, centre.y + ring do
        if math.abs(x - centre.x) == ring or math.abs(y - centre.y) == ring then
          for _, direction in ipairs(PUMP_DIRECTIONS) do
            if #spots < limit and surface.can_place_entity
            {
              name = "offshore-pump", position = {x = x, y = y}, direction = direction,
              force = force, build_check_type = defines.build_check_type.manual,
            } then
              local probe = surface.create_entity
              {
                name = "entity-ghost", inner_name = "offshore-pump",
                position = {x = x, y = y}, direction = direction, force = force,
              }
              if probe then
                local snapped = {x = probe.position.x, y = probe.position.y}
                probe.destroy()
                if not accept or accept(snapped, direction) then
                  spots[#spots + 1] = {position = snapped, direction = direction}
                end
              end
            end
          end
        end
      end
    end
    if #spots >= limit then break end
  end
  return spots
end

-- Find dry, clear room for a compact blueprint near the ore it will use. The
-- same blueprint fit check used by stamp is passed in by the caller.
function Works.factory_spot(body, centre, radius, accept, clearance)
  radius = math.min(radius or 40, 80)
  for ring = clearance or 6, radius do
    for dx = -ring, ring do
      for _, dy in ipairs({-ring, ring}) do
        local spot = {x = math.floor(centre.x) + dx, y = math.floor(centre.y) + dy}
        if body.surface.count_entities_filtered{type = "resource",
          area = {{spot.x - 3, spot.y - 3}, {spot.x + 7, spot.y + 15}}} == 0
          and accept(spot, defines.direction.north) then return spot end
      end
    end
    for dy = 1 - ring, ring - 1 do
      for _, dx in ipairs({-ring, ring}) do
        local spot = {x = math.floor(centre.x) + dx, y = math.floor(centre.y) + dy}
        if body.surface.count_entities_filtered{type = "resource",
          area = {{spot.x - 3, spot.y - 3}, {spot.x + 7, spot.y + 15}}} == 0
          and accept(spot, defines.direction.north) then return spot end
      end
    end
  end
end

-- Mark a pipe route between two real fluid ports. Connections come from the
-- game's own fluidbox geometry, so refinery and chemical-plant rotation and
-- recipe-specific ports are not guessed from coordinates in a directive.
function Works.fluid_link(body, source, source_index, target, target_index, limit)
  local function ports(entity, index)
    local found = entity.get_fluid_box_pipe_connections(index)
    return found or {}
  end
  local function tile(point)
    return {x = math.floor(point.x), y = math.floor(point.y)}
  end
  local function key(point) return point.x .. "," .. point.y end
  local surface, force = body.surface, body.force
  local max_length = tonumber(limit) or 256
  local path
  for _, first in ipairs(ports(source, source_index)) do
    for _, last in ipairs(ports(target, target_index)) do
      local start, goal = tile(first.target_position), tile(last.target_position)
      local queue, head = {start}, 1
      local previous, distance = {[key(start)] = false}, {[key(start)] = 0}
      local margin = 24
      local min_x, max_x = math.min(start.x, goal.x) - margin, math.max(start.x, goal.x) + margin
      local min_y, max_y = math.min(start.y, goal.y) - margin, math.max(start.y, goal.y) + margin
      local function available(point)
        if point.x < min_x or point.x > max_x or point.y < min_y or point.y > max_y then return false end
        if key(point) == key(start) then return true end
        local position = {x = point.x + 0.5, y = point.y + 0.5}
        if surface.count_entities_filtered{name = "pipe", position = position, radius = 0.1, force = force} > 0 then
          return key(point) == key(goal)
        end
        for _, candidate in ipairs(surface.find_entities_filtered{
          name = "entity-ghost", position = position, radius = 0.1, force = force,
        }) do
          if candidate.ghost_name == "pipe" then return true end
        end
        return surface.can_place_entity{
          name = "pipe", position = position, force = force,
          build_check_type = defines.build_check_type.manual,
        }
      end
      if available(goal) then
        while head <= #queue do
          local current = queue[head]
          head = head + 1
          if key(current) == key(goal) then
            local candidate = {current}
            while previous[key(candidate[1])] do
              table.insert(candidate, 1, previous[key(candidate[1])])
            end
            if not path or #candidate < #path then path = candidate end
            break
          end
          if distance[key(current)] < max_length then
            for _, delta in ipairs{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} do
              local next_point = {x = current.x + delta[1], y = current.y + delta[2]}
              local id = key(next_point)
              if distance[id] == nil and available(next_point) then
                previous[id] = current
                distance[id] = distance[key(current)] + 1
                queue[#queue + 1] = next_point
              end
            end
          end
        end
      end
    end
  end
  if not path then return nil, "no clear pipe route between " .. source.name .. " and " .. target.name end
  local count = 0
  for _, point in ipairs(path) do
    local position = {x = point.x + 0.5, y = point.y + 0.5}
    local exists = surface.count_entities_filtered{name = "pipe", position = position, radius = 0.1, force = force} > 0
    if not exists then
      for _, candidate in ipairs(surface.find_entities_filtered{
        name = "entity-ghost", position = position, radius = 0.1, force = force,
      }) do
        if candidate.ghost_name == "pipe" then exists = true break end
      end
    end
    if not exists then
      local placed = ghost(surface, force, "pipe", position, defines.direction.north)
      if not placed then return nil, "could not mark pipe at " .. key(point) end
      count = count + 1
    end
  end
  return {pipes = count, length = #path}
end

-- Carry a machine's output to another machine with two inserters and a belt.
-- The endpoints are chosen around the real collision boxes; only the layout
-- between those map-dependent endpoints is routed here.
function Works.item_link(body, source, target, limit)
  local surface, force = body.surface, body.force
  local function sides(entity)
    local box = entity.bounding_box
    return {
      {x = tile_centre(entity.position.x), y = math.floor(box.left_top.y) - 0.5,
        direction = defines.direction.north, dx = 0, dy = -1},
      {x = tile_centre(entity.position.x), y = math.floor(box.right_bottom.y) + 0.5,
        direction = defines.direction.south, dx = 0, dy = 1},
      {x = math.floor(box.left_top.x) - 0.5, y = tile_centre(entity.position.y),
        direction = defines.direction.west, dx = -1, dy = 0},
      {x = math.floor(box.right_bottom.x) + 0.5, y = tile_centre(entity.position.y),
        direction = defines.direction.east, dx = 1, dy = 0},
    }
  end
  local function id(point) return point.x .. "," .. point.y end
  local function clear(point, name, direction)
    return surface.can_place_entity{name = name, position = point, direction = direction,
      force = force, build_check_type = defines.build_check_type.manual}
      and surface.count_entities_filtered{name = "entity-ghost",
        area = footprint(name, point, direction), force = force} == 0
  end
  local best
  for _, output in ipairs(sides(source)) do
    local out_direction = (output.direction + 8) % 16
    if clear(output, "inserter", out_direction) then
      local start = {x = output.x + output.dx, y = output.y + output.dy}
      if clear(start, "transport-belt", defines.direction.north) then
        for _, input in ipairs(sides(target)) do
          if id(input) ~= id(output) and clear(input, "inserter", input.direction) then
            local goal = {x = input.x + input.dx, y = input.y + input.dy}
            if clear(goal, "transport-belt", defines.direction.north) then
              local queue, head = {start}, 1
              local previous, steps = {[id(start)] = false}, {[id(start)] = 0}
              local max_length = tonumber(limit) or 256
              local margin = 24
              local min_x, max_x = math.min(start.x, goal.x) - margin, math.max(start.x, goal.x) + margin
              local min_y, max_y = math.min(start.y, goal.y) - margin, math.max(start.y, goal.y) + margin
              while head <= #queue do
                local at = queue[head]
                head = head + 1
                if id(at) == id(goal) then
                  local path = {at}
                  while previous[id(path[1])] do table.insert(path, 1, previous[id(path[1])]) end
                  if not best or #path < #best.path then
                    best = {path = path, output = output, input = input}
                  end
                  break
                end
                if steps[id(at)] < max_length then
                  for _, delta in ipairs{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} do
                    local next_point = {x = at.x + delta[1], y = at.y + delta[2]}
                    local key = id(next_point)
                    if steps[key] == nil and next_point.x >= min_x and next_point.x <= max_x and
                        next_point.y >= min_y and next_point.y <= max_y and
                        clear(next_point, "transport-belt", defines.direction.north) then
                      steps[key], previous[key] = steps[id(at)] + 1, at
                      queue[#queue + 1] = next_point
                    end
                  end
                end
              end
            end
          end
        end
      end
    end
  end
  if not best then return nil, "no clear item route between " .. source.name .. " and " .. target.name end
  local placed = {}
  local function add(name, position, direction)
    local entity = ghost(surface, force, name, position, direction)
    if not entity then
      for _, old in ipairs(placed) do if old.valid then old.destroy() end end
      return false
    end
    placed[#placed + 1] = entity
    return true
  end
  if not add("inserter", best.output, (best.output.direction + 8) % 16) or
      not add("inserter", best.input, best.input.direction) then
    return nil, "could not mark the output and input inserters"
  end
  for index, point in ipairs(best.path) do
    local next_point = best.path[index + 1]
    local direction = best.input.direction
    if next_point then
      if next_point.x > point.x then direction = defines.direction.east
      elseif next_point.x < point.x then direction = defines.direction.west
      elseif next_point.y > point.y then direction = defines.direction.south
      else direction = defines.direction.north end
    end
    if not add("transport-belt", point, direction) then
      return nil, "the item route became blocked while marking it"
    end
  end
  return {belts = #best.path, inserters = 2}
end

-- A row of drills facing north, with a clear lane above them for the belt their
-- output drops onto. The row is slid around the patch to find the line with the
-- most ore under it.
function Works.drill_row(body, argument)
  local surface, force = body.surface, body.force
  local drill = argument.drill or "electric-mining-drill"
  local burner = drill == "burner-mining-drill"
  -- The 2x2 burner drill's north output vector is (-0.35, -1.3), so its
  -- receiving belt is on the left half of the tile directly in front.
  local resource = argument.resource or "coal"
  local wanted = argument.count or 4
  local patch = argument.patch

  local best
  for dy = -8, 8 do
    local y = (burner and math.floor(patch.y) or tile_centre(patch.y)) + dy
    for shift = -6, 6 do
      local row = {}
      for index = 0, wanted - 1 do
        local x = (burner and math.floor(patch.x) or tile_centre(patch.x)) + shift + index * (burner and 2 or 3)
        local centre = {x = x, y = y}
        if ore_under(surface, resource, centre) >= (burner and 2 or 5)
          and surface.can_place_entity
          {
            name = drill, position = centre, direction = defines.direction.north,
            force = force, build_check_type = defines.build_check_type.manual,
          }
          and surface.can_place_entity
          {
            name = "transport-belt", position = {x = burner and x - 0.5 or x, y = y - (burner and 1.5 or 2)}, force = force,
            build_check_type = defines.build_check_type.manual,
          }
        then
          row[#row + 1] = centre
        else
          break -- the row has to be unbroken for one belt to serve it
        end
      end
      if argument.lane_belts and #row > 0 then
        local outlet = {x = row[#row].x + 1, y = row[#row].y - 2}
        if not surface.can_place_entity{
          name = "transport-belt", position = outlet, force = force,
          build_check_type = defines.build_check_type.manual,
        } or surface.count_entities_filtered{
          name = "entity-ghost", area = footprint("transport-belt", outlet), force = force,
        } > 0 then
          row = {}
        end
      end
      if #row > (best and #best or 0) then best = row end
    end
  end

  if not best or #best == 0 then
    return nil, string.format("no room for a drill on that %s patch", resource)
  end

  local ghosts = {}
  local drill_count = 0
  for _, centre in ipairs(best) do
    local placed = ghost(surface, force, drill, centre, defines.direction.north)
    if placed then
      ghosts[#ghosts + 1] = placed
      drill_count = drill_count + 1
    end
  end
  if drill_count ~= #best then
    for _, placed in ipairs(ghosts) do if placed.valid then placed.destroy() end end
    return nil, "the drill row became blocked while marking it"
  end

  -- A multi-drill electric row needs a belt under every output, including the
  -- spaces between drills. The older belt_line callers mark their own lane.
  if argument.lane_belts then
    local first, last = best[1], best[#best]
    for x = first.x, last.x do
      local tile = ghost(surface, force, "transport-belt", {x = x, y = first.y - 2}, defines.direction.east)
      if not tile then
        for _, placed in ipairs(ghosts) do if placed.valid then placed.destroy() end end
        return nil, "the drill row's output belt is blocked"
      end
      ghosts[#ghosts + 1] = tile
    end
  end

  -- Poles under the row, on the side away from the belt, so every drill is inside
  -- somebody's supply area rather than only the one nearest the pole run.
  local poles = {}
  for index, centre in ipairs(best) do
    if not burner and (index == 1 or index % 2 == 1 or index == #best) then
      local spot = {x = centre.x, y = centre.y + 2}
      if ghost(surface, force, argument.pole or "medium-electric-pole", spot) then
        poles[#poles + 1] = spot
      end
    end
  end

  local first, last = best[1], best[#best]
  return
  {
    drills = drill_count,
    machines = best,
    poles = poles,
    lane = {
      from = {x = burner and first.x - 0.5 or first.x, y = first.y - (burner and 1.5 or 2)},
      to = {x = burner and last.x - 0.5 or last.x, y = last.y - (burner and 1.5 or 2)},
      out = argument.lane_belts and {x = last.x + 1, y = last.y - 2} or nil,
    },
  }
end

-- Route from a drill row into a pre-stamped belt or underground entrance. Both
-- ends are ghosts; the destination remains part of the blueprint. A side feed
-- keeps the entrance's direction and lets downstream inserters use its lane.
function Works.belt_link(body, from, target, limit)
  local surface, force = body.surface, body.force
  local destination
  for _, candidate in ipairs(surface.find_entities_filtered{
    name = "entity-ghost", position = target, radius = 0.2, force = force,
  }) do
    if candidate.ghost_name == "transport-belt" or candidate.ghost_name == "underground-belt" then
      destination = candidate
      break
    end
  end
  if not destination then
    destination = surface.find_entities_filtered{
      name = {"transport-belt", "underground-belt"}, position = target, radius = 0.2, force = force,
    }[1]
  end
  if not destination then return nil, "the ore bus has no belt at its marked entrance" end
  local function point_key(point) return string.format("%.1f,%.1f", point.x, point.y) end
  local function state_key(point)
    return point_key(point) .. ":" .. (point.heading or 0) .. ":" .. (point.exit and 1 or 0)
  end
  local function free(point, name, direction)
    name = name or "transport-belt"
    return surface.can_place_entity{
      name = name, position = point, direction = direction or defines.direction.north,
      force = force, build_check_type = defines.build_check_type.manual,
    } and surface.count_entities_filtered{
      name = "entity-ghost", area = footprint(name, point, direction), force = force,
    } == 0
  end
  if not free(from) then
    return nil, string.format("the drill row's outlet at %.1f,%.1f is blocked", from.x, from.y)
  end
  local function remaining(point)
    return math.abs(point.x - target.x) + math.abs(point.y - target.y)
  end
  local moves = {
    {x = 1, y = 0, direction = defines.direction.east},
    {x = -1, y = 0, direction = defines.direction.west},
    {x = 0, y = 1, direction = defines.direction.south},
    {x = 0, y = -1, direction = defines.direction.north},
  }
  local first = {x = from.x, y = from.y, steps = 0}
  local buckets = {[remaining(first)] = {first}}
  local best_steps, previous = {[state_key(first)] = 0}, {}
  local terminal, score, expanded = nil, remaining(first), 0
  local max_nodes = 50000
  local margin = 48
  local min_x, max_x = math.min(from.x, target.x) - margin, math.max(from.x, target.x) + margin
  local min_y, max_y = math.min(from.y, target.y) - margin, math.max(from.y, target.y) + margin
  local function queue(next, at, via)
    if next.x < min_x or next.x > max_x or next.y < min_y or next.y > max_y then return end
    local estimate = next.steps + remaining(next)
    if estimate > limit then return end
    local id = state_key(next)
    if best_steps[id] and best_steps[id] <= next.steps then return end
    best_steps[id], previous[id] = next.steps, {at = at, via = via}
    buckets[estimate] = buckets[estimate] or {}
    buckets[estimate][#buckets[estimate] + 1] = next
  end
  while score <= limit and expanded < max_nodes do
    local bucket = buckets[score]
    local at = bucket and table.remove(bucket)
    if at then
      if at.steps == best_steps[state_key(at)] then
        expanded = expanded + 1
        local gap = remaining(at)
        local downstream = (destination.direction == defines.direction.east and at.x == target.x + 1 and at.y == target.y)
          or (destination.direction == defines.direction.west and at.x == target.x - 1 and at.y == target.y)
          or (destination.direction == defines.direction.north and at.y == target.y - 1 and at.x == target.x)
          or (destination.direction == defines.direction.south and at.y == target.y + 1 and at.x == target.x)
        local forward = not at.exit or
          (at.heading == defines.direction.east and at.x + 1 == target.x and at.y == target.y) or
          (at.heading == defines.direction.west and at.x - 1 == target.x and at.y == target.y) or
          (at.heading == defines.direction.south and at.y + 1 == target.y and at.x == target.x) or
          (at.heading == defines.direction.north and at.y - 1 == target.y and at.x == target.x)
        -- An underground entrance accepts a side feed on only one half of
        -- its tile. Approach it from behind so either routed drill can feed
        -- the tunnel regardless of which side the pathfinder first reaches.
        local upstream = (destination.direction == defines.direction.east and at.x == target.x - 1 and at.y == target.y)
          or (destination.direction == defines.direction.west and at.x == target.x + 1 and at.y == target.y)
          or (destination.direction == defines.direction.north and at.y == target.y + 1 and at.x == target.x)
          or (destination.direction == defines.direction.south and at.y == target.y - 1 and at.x == target.x)
        if gap == 1 and not downstream and forward and
            (destination.name ~= "underground-belt" and destination.ghost_name ~= "underground-belt" or upstream) then
          terminal = at break
        end
        if at.steps < limit then
          for _, move in ipairs(moves) do
            if not at.exit or at.heading == move.direction then
              local next = {x = at.x + move.x, y = at.y + move.y,
                heading = move.direction, steps = at.steps + 1}
              if free(next) then queue(next, at, "belt") end
              -- Yellow underground belts span at most four empty/blocked tiles.
              -- Only use a pair where the surface route actually has an obstacle.
              if not at.exit and free(at, "underground-belt", move.direction) then
                local blocked = not free(next)
                for distance = 2, 5 do
                  local middle = {x = at.x + move.x * (distance - 1),
                    y = at.y + move.y * (distance - 1)}
                  if not free(middle) then blocked = true end
                  local exit = {x = at.x + move.x * distance, y = at.y + move.y * distance,
                    heading = move.direction, exit = true, steps = at.steps + distance + 2}
                  if blocked and free(exit, "underground-belt", move.direction) then
                    -- An existing underground endpoint could pair with ours.
                    local corridor = {{at.x - 0.2, at.y - 0.2}, {exit.x + 0.2, exit.y + 0.2}}
                    if move.x < 0 or move.y < 0 then
                      corridor = {{exit.x - 0.2, exit.y - 0.2}, {at.x + 0.2, at.y + 0.2}}
                    end
                    if surface.count_entities_filtered{name = "underground-belt", area = corridor} == 0 then
                      queue(exit, at, "underground")
                    end
                  end
                end
              end
            end
          end
        end
      end
    else
      score = score + 1
    end
  end
  if not terminal then
    return nil, string.format("no clear belt route from %.1f,%.1f to %.1f,%.1f within %d tiles (searched %d, score %d)",
      from.x, from.y, target.x, target.y, limit, expanded, score)
  end
  local path = {terminal}
  while previous[state_key(path[1])] do table.insert(path, 1, previous[state_key(path[1])].at) end
  local placed, undergrounds = {}, 0
  local function rollback()
    for _, entry in ipairs(placed) do if entry.valid then entry.destroy() end end
  end
  local function mark_belt(name, point, direction, output)
    local entity
    if output then
      entity = surface.create_entity{name = "entity-ghost", inner_name = name,
        position = point, direction = (direction + 8) % 16, force = force}
      local horizontal = direction == defines.direction.east or direction == defines.direction.west
      if entity and (not entity.flip{horizontal = horizontal} or
          entity.belt_to_ground_type ~= "output" or entity.direction ~= direction) then
        entity.destroy()
        entity = nil
      end
    else
      entity = ghost(surface, force, name, point, direction)
    end
    if not entity then rollback(); return nil end
    placed[#placed + 1] = entity
    return entity
  end
  for index, point in ipairs(path) do
    local next = path[index + 1]
    local direction = next and next.heading or (point.exit and point.heading or nil)
    if not direction then
      direction = target.x > point.x and defines.direction.east or
        target.x < point.x and defines.direction.west or
        target.y > point.y and defines.direction.south or defines.direction.north
    end
    local outgoing = next and previous[state_key(next)].via == "underground"
    local name = (outgoing or point.exit) and "underground-belt" or "transport-belt"
    if not mark_belt(name, point, direction, point.exit) then
      return nil, "the ore belt route became blocked while marking it"
    end
    if name == "underground-belt" then undergrounds = undergrounds + 1 end
  end
  return {belts = #placed - undergrounds, undergrounds = undergrounds, length = #path}
end

-- A belt from the drills' lane to a receiving machine, ending at an inserter.
-- Search tile by tile around obstacles and ghosts; leaving a gap would make a
-- visually plausible but nonfunctional line.
function Works.belt_line(body, argument)
  local surface, force = body.surface, body.force
  local belt = argument.belt or "transport-belt"
  local target = argument.target
  if not (target and target.valid) then return nil, "nothing to belt towards" end

  local from = argument.from
  local limit = argument.limit or 80

  -- Approach the target from whichever side the belt is coming from.
  local box = target.bounding_box
  local sides =
  {
    {x = tile_centre(target.position.x), y = math.floor(box.left_top.y) - 0.5, direction = defines.direction.north},
    {x = tile_centre(target.position.x), y = math.floor(box.right_bottom.y) + 0.5, direction = defines.direction.south},
    {x = math.floor(box.left_top.x) - 0.5, y = tile_centre(target.position.y), direction = defines.direction.west},
    {x = math.floor(box.right_bottom.x) + 0.5, y = tile_centre(target.position.y), direction = defines.direction.east},
  }

  local moves = {
    {dx = 1, dy = 0}, {dx = -1, dy = 0},
    {dx = 0, dy = 1}, {dx = 0, dy = -1},
  }
  local function key(point)
    return string.format("%.1f,%.1f", point.x, point.y)
  end
  local function available(point)
    return surface.can_place_entity{
      name = belt, position = point, force = force,
      build_check_type = defines.build_check_type.manual,
    } and surface.count_entities_filtered{
      name = "entity-ghost", area = footprint(belt, point),
    } == 0
  end
  local function route(feed)
    local function remaining(point)
      return math.abs(point.x - feed.x) + math.abs(point.y - feed.y)
    end
    local start = {x = from.x, y = from.y, steps = 0}
    local first = remaining(start)
    if first >= limit then return nil end
    local buckets = {[first] = {start}}
    local best_steps = {[key(start)] = 0}
    local previous = {}
    local target_key = key(feed)
    local score, expanded = first, 0
    while score < limit and expanded < 30000 do
      local bucket = buckets[score]
      local at = bucket and table.remove(bucket)
      if at then
        if at.steps == best_steps[key(at)] then
          if key(at) == target_key then
            local path = {at}
            while previous[key(path[1])] do table.insert(path, 1, previous[key(path[1])]) end
            if #path <= limit then return path end
            return nil
          end
          expanded = expanded + 1
          for _, move in ipairs(moves) do
            local next = {x = at.x + move.dx, y = at.y + move.dy}
            local id = key(next)
            local steps = at.steps + 1
            local estimate = steps + remaining(next)
            if estimate < limit and (not best_steps[id] or steps < best_steps[id]) and available(next) then
              next.steps = steps
              best_steps[id] = steps
              previous[id] = at
              buckets[estimate] = buckets[estimate] or {}
              buckets[estimate][#buckets[estimate] + 1] = next
            end
          end
        end
      else
        score = score + 1
      end
    end
  end

  local inserter, path
  for _, side in ipairs(sides) do
    local feed = {
      x = side.x + (side.direction == defines.direction.east and 1 or side.direction == defines.direction.west and -1 or 0),
      y = side.y + (side.direction == defines.direction.south and 1 or side.direction == defines.direction.north and -1 or 0),
    }
    if surface.count_entities_filtered{
      name = "entity-ghost", area = footprint(argument.inserter or "inserter", side, side.direction),
    } == 0 and surface.can_place_entity{
      name = argument.inserter or "inserter", position = side, direction = side.direction,
      force = force, build_check_type = defines.build_check_type.manual,
    } and available(feed) then
      path = route(feed)
      if path then inserter = {position = side, direction = side.direction} break end
    end
  end
  if not path then
    return nil, string.format("no clear belt route from %.1f,%.1f to %s at %.1f,%.1f within %d tiles",
      from.x, from.y, target.ghost_name or target.name, target.position.x, target.position.y, limit)
  end

  local placed = {}
  local function rollback()
    for _, entity in ipairs(placed) do if entity.valid then entity.destroy() end end
  end
  local entry = ghost(surface, force, argument.inserter or "inserter", inserter.position, inserter.direction)
  if not entry then return nil, "could not mark an inserter against the " .. target.name end
  placed[#placed + 1] = entry
  for index, point in ipairs(path) do
    local next = path[index + 1]
    local direction = index > 1 and placed[#placed].direction or defines.direction.north
    if next then
      if next.x > point.x then direction = defines.direction.east
      elseif next.x < point.x then direction = defines.direction.west
      elseif next.y > point.y then direction = defines.direction.south
      else direction = defines.direction.north end
    end
    local tile = ghost(surface, force, belt, point, direction)
    if not tile then rollback(); return nil, "belt route became blocked while marking it" end
    placed[#placed + 1] = tile
  end
  return {belts = #path, length = #path}
end

-- Poles close enough together to carry power the whole way.
function Works.pole_line(body, argument)
  local surface, force = body.surface, body.force
  local pole = argument.pole or "medium-electric-pole"
  local spacing = argument.spacing or 7
  local from, to = argument.from, argument.to

  local dx, dy = to.x - from.x, to.y - from.y
  local length = math.sqrt(dx * dx + dy * dy)
  if length < 1 then return {poles = 0} end
  local steps = math.ceil(length / spacing)

  local placed, last_spot = 0, {x = from.x, y = from.y}
  for index = 1, steps do
    local at =
    {
      x = tile_centre(from.x + dx * index / steps),
      y = tile_centre(from.y + dy * index / steps),
    }
    -- Nudge around anything in the way rather than giving up on the run.
    local found = false
    for ring = 0, 3 do
      for dx = -ring, ring do
        for dy = -ring, ring do
          if not found and (math.abs(dx) == ring or math.abs(dy) == ring or ring == 0) then
            local spot = {x = at.x + dx, y = at.y + dy}
            local gap = math.sqrt((spot.x - last_spot.x) ^ 2 + (spot.y - last_spot.y) ^ 2)
            -- Wire reach for a medium pole is 9: a gap wider than that is a
            -- broken run, which is worse than a pole in a slightly odd place.
            if gap <= (argument.reach or 8)
              and surface.count_entities_filtered{name = pole, position = spot, radius = 1.5} == 0
              and ghost(surface, force, pole, spot) then
              placed = placed + 1
              last_spot = spot
              found = true
            end
          end
        end
      end
    end
  end
  return {poles = placed}
end

return Works
