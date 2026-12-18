-- The body: a character entity with no player attached. It walks, it can be
-- hurt, and it dies like anyone else's character -- the only difference is that
-- its intentions arrive over RCON instead of from a keyboard.

local Body = {}
local Voice = require("script.voice")

-- Not named after any model: this is a scripted crewmate that runs directives on
-- its own, and an operator -- a person, or a model asked for help -- is the
-- exception rather than the thing driving it.
local NAME = "Crew"
local active = "crew"
local COLOR = {r = 0.85, g = 0.55, b = 0.30}
local ARRIVAL = 1.5      -- tiles; close enough to call it arrived
local FOLLOW_GAP = 4     -- tiles; how far behind a player it trails
local STUCK_TICKS = 90   -- no progress for this long means try another way
local PATH_REQUEST_TIMEOUT = 60 * 5
local SIDESTEPS_BEFORE_SAYING = 4  -- shuffles to try quietly before asking for help
local REAL_PROGRESS = 0.5          -- tiles closer to the goal that count as getting somewhere

-- Things standing in a tile that a character cannot simply walk through. Ore,
-- dropped items and corpses are on the ground, not in the way.
local PASSABLE = {resource = true, ["item-entity"] = true, corpse = true,
  ["character-corpse"] = true, ["entity-ghost"] = true, ["tile-ghost"] = true,
  ["flying-text"] = true, ["highlight-box"] = true, particle = true,
  explosion = true, smoke = true, ["smoke-with-trigger"] = true}
local RESPAWN_DELAY = 60 * 10

local function crew()
  storage.crew = storage.crew or {}
  return storage.crew
end

-- Bodies besides Crew, each with its own storage slot, display name and colour.
-- Guard is a protector body: it keeps turrets loaded and repaired.
local OTHERS = {mate = {name = "Mate", color = {r = 0.35, g = 0.70, b = 0.90}},
  guard = {name = "Guard", color = {r = 0.80, g = 0.25, b = 0.25}},
  brute = {name = "Brute", color = {r = 0.70, g = 0.35, b = 0.95}}}
local ORDER = {"mate", "guard", "brute"}

local function named_states()
  storage.crew = storage.crew or {}
  for name in pairs(OTHERS) do storage[name] = storage[name] or {} end
  storage.bodies = storage.bodies or {}
  storage.bodies.crew = storage.crew
  for name in pairs(OTHERS) do storage.bodies[name] = storage[name] end
  if active ~= "crew" then
    storage.bodies.crew, storage.bodies[active] = storage[active], storage.crew
  end
  return storage.bodies
end

-- Existing saves keep Crew in storage.crew. While a Mate operation runs, swap
-- the active state into that legacy slot so every existing verb uses its own
-- plan, pockets, path, and job without a second implementation.
function Body.with(name, action)
  named_states()
  name = name or "crew"
  if name ~= "crew" and not OTHERS[name] then error("unknown body: " .. tostring(name)) end
  local previous = active
  if name == previous then return action() end
  if previous ~= "crew" and name ~= "crew" then
    -- Only one body is swapped in at a time: go back to Crew, then to the other.
    return Body.with("crew", function() return Body.with(name, action) end)
  end
  -- The slot being exchanged with the legacy storage.crew: the body being
  -- entered, or (returning to Crew) the one currently swapped in.
  local slot = name == "crew" and previous or name
  local original = storage.crew or {}
  local other = storage[slot] or {}
  if name ~= "crew" then
    other.personalities = original.personalities
    other.catalogue = original.catalogue
  end
  storage.crew, storage[slot], active = other, original, name
  Voice.context(active)
  local success, a, b, c = pcall(action)
  storage.crew, storage[slot], active = original, other, previous
  Voice.context(active)
  if not success then error(a) end
  return a, b, c
end

function Body.each(action)
  named_states()
  local states = {}
  for _, name in ipairs(ORDER) do states[name] = storage.bodies[name] end
  Body.with("crew", function() action("crew") end)
  for _, name in ipairs(ORDER) do
    local other = states[name]
    if other and (other.body or other.respawn_at or other.job or other.plan) then
      Body.with(name, function() action(name) end)
    end
  end
end

function Body.name()
  return OTHERS[active] and OTHERS[active].name or NAME
end

function Body.names()
  local list = {"crew"}
  for _, name in ipairs(ORDER) do list[#list + 1] = name end
  return list
end

function Body.current()
  return active
end

function Body.shared()
  return named_states().crew
end

local function label(body)
  local state = crew()
  if state.label and rendering.get_object_by_id(state.label) then
    rendering.get_object_by_id(state.label).destroy()
  end
  local object = rendering.draw_text
  {
    text = Body.name(),
    surface = body.surface,
    target = {entity = body, offset = {0, -2.4}},
    color = COLOR,
    scale = 1.2,
    alignment = "center",
    scale_with_zoom = false,
  }
  state.label = object.id
end

function Body.get()
  local state = crew()
  if state.body and state.body.valid then return state.body end
  return nil
end

-- The nametag is a render object made when the body was spawned, and it outlives
-- a rename: changing the constant does nothing to one already sitting in a save.
-- Redrawing it on load is what actually renames him.
-- One place that knows how the agent's voice looks in chat.
function Body.say(message, kind, key)
  return Voice.say(message, kind, key)
end

function Body.relabel()
  local body = Body.get()
  if body then label(body) end
end

function Body.spawn(surface, position, force)
  local state = crew()
  if state.body and state.body.valid then state.body.destroy() end

  local spot = surface.find_non_colliding_position("character", position, 32, 0.5) or position
  local body = surface.create_entity{name = "character", position = spot, force = force}
  if not body then return nil, "no room to spawn a character there" end

  body.color = OTHERS[active] and OTHERS[active].color or COLOR
  state.body = body
  state.goal = nil
  state.goal_gap = nil
  state.follow = nil
  state.stuck_since = nil
  state.closest_gap = nil
  state.progress_target = nil
  state.sidesteps = nil
  state.path = nil
  state.path_step = nil
  state.path_request = nil
  state.path_asked = nil
  label(body)
  return body
end

function Body.ensure(force)
  local body = Body.get()
  if body then return body end
  local surface = game.surfaces.nauvis
  local position = {x = 0, y = 0}
  if active ~= "crew" then
    -- While another body is swapped in, its slot holds Crew's state: start beside Crew.
    local first = storage[active] and storage[active].body
    if first and first.valid then
      surface, position = first.surface, first.position
    end
  end
  for _, player in pairs(game.connected_players) do
    if player.character and active == "crew" then
      surface, position = player.surface, player.position
      break
    end
  end
  return Body.spawn(surface, position, force or game.forces.player)
end

-- Ask the game's own pathfinder rather than steering blind. Straight-line
-- steering walks a companion into the first lake or cliff it meets and then
-- stands there sidestepping, which is no use in a loop that is supposed to run
-- without anyone watching it.
function Body.walk_to(position, radius)
  local state = crew()
  local body = Body.get()
  if not body then return end

  local goal = {x = position.x, y = position.y}
  local same_goal = state.goal and state.goal.x == goal.x and state.goal.y == goal.y
  -- A path that is not working is worse than no path: the body follows it into
  -- the same tree over and over because the route still looks valid. Once
  -- sidestepping has failed a few times, throw the route away and ask again
  -- from where the body actually is, which is the one thing that can produce a
  -- different answer.
  local repath = (state.sidesteps or 0) >= SIDESTEPS_BEFORE_SAYING
  if state.path_request and game.tick - (state.path_asked or game.tick) > PATH_REQUEST_TIMEOUT then
    state.path_request = nil -- discard a reply that is no longer useful
  end
  if repath then
    state.path = nil
    state.path_step = nil
    state.path_request = nil
    state.path_asked = nil
    state.sidesteps = 0
    state.progress_target = nil
    state.stuck_since = nil
  end
  if same_goal and not repath and (state.path or state.path_request) then
    return -- already heading there, with a path or one on the way
  end
  -- A failed request must not turn into one request per tick; walking carries on
  -- in a straight line in the meantime either way.
  if same_goal and state.path_asked and game.tick - state.path_asked < 180 then
    return
  end

  state.goal = goal
  state.goal_gap = math.min(radius or ARRIVAL, ARRIVAL)
  state.follow = nil
  if not same_goal then
    state.stuck_since = nil
    state.closest_gap = nil
    state.progress_target = nil
    state.sidesteps = nil
    state.path = nil
    state.path_step = nil
  end
  state.path_asked = game.tick
  state.path_request = body.surface.request_path
  {
    -- The body's real footprint, not a guess at it. A box narrower than the
    -- character makes the pathfinder route through gaps it cannot actually fit
    -- through, and the walk ends pinned in the gap.
    bounding_box = prototypes.entity["character"].collision_box,
    collision_mask = prototypes.entity["character"].collision_mask,
    start = body.position,
    -- The body stands at the start and collides with its own mask; without
    -- this the pathfinder reports no path at all and Crew walks blind.
    entity_to_ignore = body,
    goal = goal,
    force = body.force,
    -- Generous: a shoreline goal is often a tile the character cannot stand on,
    -- and a path that ends near it is exactly as useful.
    -- Callers that must end within reach (mining) pass a tight radius: with 6,
    -- a path can "arrive" on the wrong side of a wall 4 tiles from the ore.
    radius = radius or 6,
    -- Straight-line preference draws routes through whatever happens to be in
    -- the way, which in a forest is trees. Resolution is the bigger one: a
    -- negative modifier coarsens the grid below one tile per cell, and the gaps
    -- between trees are a tile wide, so a coarse grid cannot see the way
    -- through at all and reports open ground where a thicket is.
    pathfind_flags = {cache = false, prefer_straight_paths = false, low_priority = false},
    path_resolution_modifier = 0,
  }
end

script.on_event(defines.events.on_script_path_request_finished, function(event)
  Body.each(function()
    local state = crew()
    if state.path_request ~= event.id then return end
    state.path_request = nil
    if event.try_again_later then
      state.path_result = "try again later"
    -- Steering straight at the goal is the fallback, and it is the one that
    -- walks into things. Clear the throttle so the next tick asks again rather
    -- than steering blind for the full retry window.
    state.path = nil
    state.path_asked = nil
      return
    end
    state.path = event.path
    state.path_step = 1
    state.path_result = event.path and ("found " .. #event.path) or "no path"
  end)
end)

function Body.follow(player)
  local state = crew()
  state.follow = player and player.index or nil
  state.goal = nil
  state.goal_gap = nil
  state.stuck_since = nil
  state.closest_gap = nil
  state.progress_target = nil
  state.sidesteps = nil
  state.path = nil
  state.path_step = nil
  state.path_request = nil
end

-- Whether it already has somewhere to be. Used to tell "idle" apart from
-- "walking somewhere on its own", which look identical from outside.
function Body.busy()
  local state = crew()
  return state.goal ~= nil or state.follow ~= nil
end

function Body.halt()
  local state = crew()
  state.goal = nil
  state.goal_gap = nil
  state.follow = nil
  state.path = nil
  state.path_step = nil
  state.path_request = nil
  local body = Body.get()
  if body then body.walking_state = {walking = false} end
end

-- Eight-way steering. Good enough to cross a base; it is not a path finder, so
-- the stuck check below is what gets it around a wall.
local DIRECTIONS =
{
  {dx =  0, dy = -1, direction = defines.direction.north},
  {dx =  1, dy = -1, direction = defines.direction.northeast},
  {dx =  1, dy =  0, direction = defines.direction.east},
  {dx =  1, dy =  1, direction = defines.direction.southeast},
  {dx =  0, dy =  1, direction = defines.direction.south},
  {dx = -1, dy =  1, direction = defines.direction.southwest},
  {dx = -1, dy =  0, direction = defines.direction.west},
  {dx = -1, dy = -1, direction = defines.direction.northwest},
}
local SIDESTEP_TURNS = {0, 2, -2, 4, -4}

local function heading(from, to)
  local dx, dy = to.x - from.x, to.y - from.y
  local best, best_dot = DIRECTIONS[1], -math.huge
  local length = math.sqrt(dx * dx + dy * dy)
  if length == 0 then return best.direction end
  for _, candidate in ipairs(DIRECTIONS) do
    local dot = (dx / length) * candidate.dx + (dy / length) * candidate.dy
    if dot > best_dot then best, best_dot = candidate, dot end
  end
  return best.direction
end

local function distance(a, b)
  local dx, dy = a.x - b.x, a.y - b.y
  return math.sqrt(dx * dx + dy * dy)
end

-- While a path is in hand the immediate target is the next waypoint on it.
local function waypoint(state, body)
  if not state.path then return nil end
  local step = state.path[state.path_step]
  if not step then
    state.path = nil
    state.path_step = nil
    return nil
  end
  local dx, dy = body.position.x - step.position.x, body.position.y - step.position.y
  -- Tight enough that the body does not cut a corner into the obstacle the
  -- path was routed around; 8-way steering overshoots a looser radius.
  if math.sqrt(dx * dx + dy * dy) <= 0.5 then
    state.path_step = state.path_step + 1
    return waypoint(state, body)
  end
  return step.position
end

local function target_of(state)
  if state.follow then
    local player = game.get_player(state.follow)
    if player and player.connected and player.character then
      return player.position, FOLLOW_GAP, player.surface
    end
    state.follow = nil
    return nil
  end
  if state.goal then return state.goal, state.goal_gap or ARRIVAL end
  return nil
end

local function describe(entity)
  if entity.type == "tree" then return "a tree" end
  if entity.type == "simple-entity" then return "a rock" end
  return entity.name
end

-- What is immediately in front, so a person watching can deal with it instead
-- of guessing why the body is shuffling on the spot.
local function blocker(body, target)
  local dx, dy = target.x - body.position.x, target.y - body.position.y
  local length = math.sqrt(dx * dx + dy * dy)
  if length == 0 then return nil end
  local ahead = {x = body.position.x + dx / length * 1.2, y = body.position.y + dy / length * 1.2}
  local found = body.surface.find_entities_filtered
  {
    area = {{ahead.x - 0.7, ahead.y - 0.7}, {ahead.x + 0.7, ahead.y + 0.7}},
  }
  for _, entity in ipairs(found) do
    if entity.valid and entity ~= body and entity.type ~= "character" and not PASSABLE[entity.type] then
      return entity
    end
  end
  return nil
end

local function step(state, body)
  local target, gap, surface = target_of(state)
  if not target then
    body.walking_state = {walking = false}
    return
  end
  if surface and surface ~= body.surface then
    body.walking_state = {walking = false}
    return
  end
  if distance(body.position, target) <= gap then
    body.walking_state = {walking = false}
    state.goal = nil
    state.goal_gap = nil
    state.path = nil
    state.path_step = nil
    state.stuck_since = nil
    state.closest_gap = nil
    state.progress_target = nil
    state.sidesteps = nil
    state.path_request = nil
    return
  end

  -- A waypoint changes the steering target, not the movement checks. Returning
  -- here used to bypass the pinned timer whenever a path was available.
  local next_position = state.goal and waypoint(state, body) or nil
  local direction = heading(body.position, next_position or target)

  -- A detour can move away from the final goal while correctly following a
  -- path. Count progress toward the current waypoint instead. Mere movement
  -- along a shore or wall does not clear the pinned timer.
  local gap_now = distance(body.position, target)
  local progress_target = next_position or target
  local progress_gap = distance(body.position, progress_target)
  if not state.progress_target or distance(state.progress_target, progress_target) > 0.05 then
    state.progress_target = {x = progress_target.x, y = progress_target.y}
    state.closest_gap = progress_gap
    state.stuck_since = game.tick
    state.sidesteps = 0
  elseif progress_gap < (state.closest_gap or progress_gap) - REAL_PROGRESS then
    state.closest_gap = progress_gap
    state.stuck_since = game.tick
    if (state.sidesteps or 0) > 0 then
      state.sidesteps = 0
      Voice.forget("stuck")
    end
  end

  -- Sidestep when pinned against something: rotate the heading rather than
  -- grinding into the obstacle forever. Sidestepping usually works, so the
  -- first few tries stay quiet; what is not worth doing quietly is shuffling
  -- against the same tree while somebody watches and wonders whether the mod
  -- has hung. After a few failures, say what is in the way so it can be cleared.
  if state.stuck_since and game.tick - state.stuck_since > STUCK_TICKS then
    state.stuck_since = game.tick
    state.sidesteps = (state.sidesteps or 0) + 1
    if state.sidesteps == SIDESTEPS_BEFORE_SAYING then
      local obstruction = blocker(body, target)
      if obstruction then
        Body.say(string.format("stuck on %s at %.0f,%.0f -- %.0f tiles short. Clearing it would help.",
          describe(obstruction), obstruction.position.x, obstruction.position.y, gap_now),
          "stuck", "stuck")
      else
        Body.say(string.format("stuck at %.0f,%.0f and not getting closer -- %.0f tiles short.",
          body.position.x, body.position.y, gap_now), "stuck", "stuck")
      end
    end
  end
  -- Hold each sidestep long enough to walk around a blocker. A single tick's
  -- turn is immediately undone by the next tick's normal heading.
  direction = (direction + SIDESTEP_TURNS[math.min((state.sidesteps or 0) + 1, #SIDESTEP_TURNS)]) % 16
  body.walking_state = {walking = true, direction = direction}

end

-- A player-less character will not hold the mining animation: the engine clears
-- mining_state every tick, and setting it again each tick does not make it stick.
-- So say what it is doing in text above its head instead. Standing motionless
-- while ore quietly disappears looks broken; a sign saying "mining coal 34/100"
-- does not.
function Body.sign(text)
  local state = crew()
  if state.sign_id then
    local existing = rendering.get_object_by_id(state.sign_id)
    if existing then existing.destroy() end
    state.sign_id = nil
  end
  state.sign_text = text
  local body = Body.get()
  if not (text and body) then return end
  local object = rendering.draw_text
  {
    text = text,
    surface = body.surface,
    target = {entity = body, offset = {0, -1.9}},
    color = {r = 0.9, g = 0.9, b = 0.9},
    scale = 0.9,
    alignment = "center",
    scale_with_zoom = false,
  }
  state.sign_id = object.id
end

function Body.showing()
  return crew().sign_text
end

-- A pin on the map, because the sign over its head only helps if you are
-- already looking at it. Rendered text does not reach the minimap; a chart tag
-- is the one thing that does, so the pin is moved by replacing it -- a tag's
-- position cannot be reassigned.
local PIN_MOVE = 6            -- tiles of drift before the pin is worth redrawing
local PIN_EVERY = 30          -- half a second; a walking body does not outrun this
local PIN_ICON = {type = "virtual", name = "signal-C"}

local function drop_pin(state)
  if state.pin and state.pin.valid then state.pin.destroy() end
  state.pin = nil
end

function Body.pin(force_redraw)
  local state = crew()
  if state.pin_off then
    drop_pin(state)
    return
  end
  local body = Body.get()
  if not body then
    drop_pin(state)
    return
  end
  local existing = state.pin
  if existing and existing.valid and not force_redraw then
    if existing.surface == body.surface
      and distance(existing.position, body.position) < PIN_MOVE then
      return
    end
  end
  drop_pin(state)
  -- No charted-ground check here on purpose: a tag can be placed on ground
  -- nobody has explored, and that is exactly where a companion gets lost. An
  -- earlier version guarded on is_chunk_charted and so refused to pin the body
  -- in the one situation the pin exists for.
  state.pin = body.force.add_chart_tag(body.surface,
    {position = body.position, icon = PIN_ICON, text = Body.name()})
end

-- Whether the pin is wanted at all; returns the state it ended up in.
function Body.pin_enabled(wanted)
  local state = crew()
  if wanted == nil then return not state.pin_off end
  state.pin_off = not wanted or nil
  Body.pin(true)
  return not state.pin_off
end

script.on_event(defines.events.on_tick, function()
  Body.each(function()
    local state = crew()
    local body = Body.get()
    if game.tick % PIN_EVERY == 0 then Body.pin() end
    if body then
      step(state, body)
    elseif state.respawn_at and game.tick >= state.respawn_at then
      state.respawn_at = nil
      local made, err = Body.ensure()
      Body.say(made and "back on my feet." or ("cannot respawn: " .. err), made and "life" or "error")
    end
  end)
end)

script.on_event(defines.events.on_entity_died, function(event)
  Body.each(function()
    local state = crew()
    if state.body and event.entity == state.body then
      state.body = nil
      state.respawn_at = game.tick + RESPAWN_DELAY
      Body.say("I died. Back in ten seconds.", "life")
    end
  end)
end, {{filter = "name", name = "character"}})

Body.NAME = NAME
Body.COLOR = COLOR
return Body
