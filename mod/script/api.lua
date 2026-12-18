-- The seam the bridge talks to. Every call returns a JSON string, because RCON
-- hands back exactly what rcon.print writes and nothing more.

local Body = require("script.body")
local Senses = require("script.senses")
local Hands = require("script.hands")
local Plan = require("script.plan")
local Works = require("script.works")
local Craft = require("script.craft")
local Personality = require("script.personality")
local Voice = require("script.voice")
local Job = require("script.job")
local Stash = require("script.stash")
local Camera = require("script.camera")
local AutoResearch = require("script.autoresearch")
local Brute = require("script.brute")
local reply = Voice.reply

-- Summoning never needs a personality. A primary (and secondary) may be passed to
-- pick the voice, and are validated together; passing nothing leaves it alone.
local function choose_for_summon(argument)
  return Personality.choose(argument.primary, argument.secondary)
end

local function ok(value)
  return helpers.table_to_json({ok = true, result = value or {}})
end

local function fail(message)
  return helpers.table_to_json({ok = false, error = message})
end

-- Factorio serializes an empty Lua table as {}, even when it represents a list.
-- helpers.table_to_json only accepts tables, so scalars are encoded by
-- wrapping them in a one-element array and stripping the brackets.
local function json_value(value)
  if value == nil then return "null" end
  if type(value) == "table" then return helpers.table_to_json(value) end
  if type(value) == "boolean" then return value and "true" or "false" end
  return string.sub(helpers.table_to_json({value}), 2, -2)
end

-- Build the research lists explicitly so raw remote callers see stable arrays.
local function json_array(entries, encode)
  local values = {}
  for _, entry in ipairs(entries or {}) do
    values[#values + 1] = encode and encode(entry) or json_value(entry)
  end
  return "[" .. table.concat(values, ",") .. "]"
end

local function research_state_json(state)
  local function tech_json(tech)
    return '{"name":' .. json_value(tech.name)
      .. ',"unit_count":' .. json_value(tech.unit_count)
      .. ',"unit_time":' .. json_value(tech.unit_time)
      .. ',"ingredients":' .. json_array(tech.ingredients) .. '}'
  end
  return '{"ok":true,"result":{"current":' .. json_value(state.current or nil)
    .. ',"queue":' .. json_array(state.queue)
    .. ',"progress":' .. json_value(state.progress)
    .. ',"researched":' .. json_array(state.researched)
    .. ',"researchable_now":' .. json_array(state.researchable_now, tech_json)
    .. ',"queue_actions":' .. json_array(state.queue_actions) .. '}}'
end

local function guarded(handler)
  return function(argument)
    argument = argument or {}
    local success, value = pcall(function()
      return Body.with(argument.body, function() return handler(argument) end)
    end)
    if not success then return fail(tostring(value)) end
    return value
  end
end

-- These controls always address the dedicated trial body, including calls from Crew.
local function brute_control(operation, spawn)
  return guarded(function()
    return Body.with("brute", function()
      if spawn then
        local body, err = Body.ensure(game.forces.player)
        if not body then return fail(err) end
      end
      local state, err = operation()
      if not state then return fail(err) end
      return ok(state)
    end)
  end)
end

local interface =
{
  brute_start = brute_control(Brute.start, true),
  brute_stop = brute_control(Brute.stop),
  brute_status = brute_control(Brute.status),

  camera_navigate = guarded(function(argument)
    local state, err = Camera.navigate(argument)
    if not state then return fail(err) end
    return ok(state)
  end),

  camera_follow = guarded(function(argument)
    local state, err = Camera.follow(argument.player, argument.zoom, argument.target)
    if not state then return fail(err) end
    return ok(state)
  end),

  camera_next = guarded(function(argument)
    local state, err = Camera.next(argument.player)
    if not state then return fail(err) end
    return ok(state)
  end),

  camera_stop = guarded(function(argument)
    local state, err = Camera.stop(argument.player)
    if not state then return fail(err) end
    return ok(state)
  end),

  camera_status = guarded(function(argument)
    local state, err = Camera.status(argument.player)
    if not state then return fail(err) end
    return ok(state)
  end),

  status = guarded(function()
    local state = Senses.status()
    state.job = Job.status()
    state.auto = Personality.auto()
    return ok(state)
  end),

  -- Automatic work (the research path and standing orders) is off until the
  -- player turns it on. Asked with no argument, it only reports.
  auto = guarded(function(argument)
    if argument.enabled ~= nil then Personality.set_auto(argument.enabled == true) end
    return ok({auto = Personality.auto()})
  end),

  -- The three things a player can direct, whether typed as /crew or understood
  -- from ordinary chat by the bridge. Both arrive here, so they cannot differ.
  -- With no body yet the first request brings one: nobody should have to
  -- summon before asking.
  job_build = guarded(function(argument)
    if not Body.get() then
      local made, err = Body.ensure(game.forces.player)
      if not made then return fail(err) end
    end
    local started, why = Job.build(argument.item, argument.count, argument.player)
    if not started then return fail(why) end
    return ok(Job.status())
  end),

  job_research = guarded(function(argument)
    if not Body.get() then
      local made, err = Body.ensure(game.forces.player)
      if not made then return fail(err) end
    end
    local started, why = Job.research(argument.player)
    if not started then return fail(why) end
    return ok(Job.status())
  end),

  job_stop = guarded(function()
    Job.stop()
    return ok({stopped = true})
  end),

  job_status = guarded(function()
    return ok(Job.status())
  end),

  -- Explicit campaign control: one validated lab technology per call. This is
  -- separate from job_research, which only feeds what is already queued.
  research_auto = guarded(function(argument)
    local state, err = AutoResearch.configure(argument)
    if not state then return fail(err) end
    return ok(state)
  end),

  research_auto_status = guarded(function()
    return ok(AutoResearch.status())
  end),

  queue_research = guarded(function(argument)
    local queued, why = Job.queue_research(argument.tech)
    if not queued then return fail(why) end
    Body.say("queued research: " .. queued.tech, "work")
    return ok(queued)
  end),

  research_state = guarded(function()
    return research_state_json(Job.research_state())
  end),

  -- The bridge could not start the directive a job asked for.
  job_blocked = guarded(function(argument)
    Job.blocked(argument.message)
    return ok({})
  end),

  -- Recipe names the chat agent may use: every real recipe, and which are still
  -- locked, so it offers what this game has unlocked and the mod can say exactly
  -- why anything else is refused.
  recipes = guarded(function()
    local names, locked = {}, {}
    for name, recipe in pairs(game.forces.player.recipes) do
      if not recipe.hidden then
        names[#names + 1] = name
        if not recipe.enabled then locked[#locked + 1] = name end
      end
    end
    table.sort(names)
    table.sort(locked)
    return ok({names = names, locked = locked})
  end),

  look = guarded(function(argument)
    return ok(Senses.look(argument.radius))
  end),

  hear = guarded(function()
    return ok(Senses.hear())
  end),

  epm_chat_after = guarded(function(argument)
    return ok(Senses.epm_chat_after(argument.sequence))
  end),

  chat_after = guarded(function(argument)
    return ok(Senses.chat_after(argument.sequence))
  end),

  say = guarded(function(argument)
    local message = argument.message
    if not message or message == "" then return fail("nothing to say") end
    Body.say(message, argument.kind, argument.key)
    return ok({said = message})
  end),

  spawn = guarded(function(argument)
    local surface = game.get_surface(argument.surface or "nauvis")
    if not surface then return fail("no such surface: " .. tostring(argument.surface)) end
    local selected, selection_error = choose_for_summon(argument)
    if not selected then return fail(selection_error) end
    local position = argument.position
    if not position then
      local player = argument.player and game.get_player(argument.player) or game.connected_players[1]
      position = player and player.position or {x = 0, y = 0}
      surface = player and player.surface or surface
    end
    local body, err = Body.spawn(surface, position, game.forces.player)
    if not body then return fail(err) end
    return ok({name = Body.name(), position = body.position, surface = body.surface.name})
  end),

  -- Shared by /crew come and automation, so neither can skip the first choice.
  summon = guarded(function(argument)
    local player
    if argument.player then player = game.get_player(argument.player)
    else player = game.connected_players[1] end
    if argument.player and not player then return fail("no such player: " .. tostring(argument.player)) end
    local selected, selection_error = choose_for_summon(argument)
    if not selected then return fail(selection_error) end
    local body, err = Body.ensure(player and player.force or game.forces.player)
    if not body then return fail(err) end
    if player then Body.follow(player) end
    local primary, secondary = Personality.current(), Personality.second()
    return ok({following = player and player.name or nil,
      primary = primary and primary.name or nil,
      secondary = secondary and secondary.name or nil})
  end),

  walk_to = guarded(function(argument)
    if not Body.get() then return fail("no body in the world; spawn one first") end
    if not (argument.x and argument.y) then return fail("walk_to needs x and y") end
    Body.walk_to({x = argument.x, y = argument.y})
    return ok({walking_to = {x = argument.x, y = argument.y}})
  end),

  follow = guarded(function(argument)
    if not Body.get() then return fail("no body in the world; spawn one first") end
    local player = game.get_player(argument.player or 1)
    if not player then return fail("no such player: " .. tostring(argument.player)) end
    Body.follow(player)
    return ok({following = player.name})
  end),

  halt = guarded(function()
    Body.halt()
    return ok({stopped = true})
  end),

  -- Directives arrive compiled by the bridge: the mod never reads files, because
  -- a Factorio mod cannot.
  run_plan = guarded(function(argument)
    local plan, err = Plan.start(argument)
    if not plan then return fail(err) end
    return ok({name = plan.name, steps = #plan.steps})
  end),

  shared_chest_place = guarded(function(argument)
    local near = argument.near
    if near ~= nil and (type(near) ~= "table" or type(near.x) ~= "number" or type(near.y) ~= "number") then
      return fail("near needs numeric x and y")
    end
    local plan, err = Plan.start({name = "shared chest", steps = {{["do"] = "shared_chest_place", near = near}}})
    if not plan then return fail(err) end
    return ok({name = plan.name, state = plan.state})
  end),

  stash = guarded(function(argument)
    local _, err = Stash.chest()
    if err then return fail(err) end
    local plan, why = Plan.start({name = "stash", steps = {{["do"] = "stash", keep = argument.keep}}})
    if not plan then return fail(why) end
    return ok({name = plan.name, state = plan.state})
  end),

  fetch = guarded(function(argument)
    local _, err = Stash.chest()
    if err then return fail(err) end
    if type(argument.item) ~= "string" or not prototypes.item[argument.item] then
      return fail("fetch needs a real item name")
    end
    if type(argument.count) ~= "number" or argument.count < 1 or argument.count % 1 ~= 0 then
      return fail("fetch needs a positive integer count")
    end
    local plan, why = Plan.start({name = "fetch", steps = {{["do"] = "fetch", item = argument.item, count = argument.count}}})
    if not plan then return fail(why) end
    return ok({name = plan.name, state = plan.state})
  end),

  shared_chest_status = guarded(function()
    local result, err = Stash.status_json()
    if not result then return fail(err) end
    return result
  end),

  -- Whether the body marks itself on the map. Good for finding it when it has
  -- wandered off on a standing order, and for turning the marker off when a
  -- map full of tags is worse than a lost companion.
  pin = guarded(function(argument)
    local on = Body.pin_enabled(argument.enabled)
    return ok({pinned = on})
  end),

  -- What technology the body is working towards and why, for anything driving
  -- it that wants the goal rather than the current step.
  research = guarded(function()
    local aim = Personality.aim()
    local force = game.forces.player
    return ok(
    {
      aim = aim or false,
      pursuing = Personality.pursuing() or false,
      researching = force.current_research and force.current_research.name or false,
      progress = force.research_progress,
    })
  end),

  plan_status = guarded(function()
    return ok(Plan.status())
  end),

  cancel_plan = guarded(function()
    return ok({cancelled = Plan.cancel()})
  end),

  -- What a directive would cost, before starting it: the blueprint's own bill of
  -- materials, checked against what the body is carrying.
  blueprint_needs = guarded(function(argument)
    local body = Body.get()
    if not body then return fail("no body in the world") end
    local needs, err = Hands.blueprint_cost(argument.blueprint)
    if not needs then return fail(err) end
    for _, extra in pairs(argument.supplies or {}) do
      needs[#needs + 1] = extra
    end
    return ok({needs = needs, missing = Hands.missing(body, needs)})
  end),

  -- Where an offshore pump could actually go near a point: water edges are the
  -- one thing a directive cannot assume.
  pump_spots = guarded(function(argument)
    local body = Body.get()
    if not body then return fail("no body in the world") end
    local centre = argument.position or body.position
    local accept = Works.blueprint_fits(body, argument.blueprint, argument.align)
    local spots = Works.pump_spots(body, centre, argument.radius, argument.limit, accept)
    return ok({spots = spots, searched = centre, radius = argument.radius or 64})
  end),

  -- The game cannot read the directive files, so /crew do leaves a request here
  -- and the bridge, which is already running, picks it up and compiles it.
  take_requests = guarded(function()
    local state = storage.crew or {}
    local pending = state.requests or {}
    state.requests = {}
    return ok({requests = pending})
  end),

  -- ...and the bridge tells the game what it knows how to do, so /crew do can
  -- list the directives without leaving the game.
  set_catalogue = guarded(function(argument)
    local shared = Body.shared()
    shared.catalogue = argument.directives or {}
    storage.crew.catalogue = shared.catalogue
    if storage.mate then storage.mate.catalogue = shared.catalogue end
    return ok({known = #(argument.directives or {})})
  end),

  -- The same queue /crew do writes to, reachable from outside the game as well.
  request = guarded(function(argument)
    if not argument.directive then return fail("which directive?") end
    storage.crew = storage.crew or {}
    storage.crew.requests = storage.crew.requests or {}
    table.insert(storage.crew.requests, {
      directive = argument.directive,
      player = argument.player or "bridge",
      parameters = argument.parameters,
    })
    return ok({queued = argument.directive})
  end),

  -- Where the nearest patch of something is, without committing to anything.
  find_resource = guarded(function(argument)
    local body = Body.get()
    if not body then return fail("no body in the world") end
    local found, err = Works.find_resource(body, argument.resource or "coal", argument.radius)
    if not found then return fail(err) end
    return ok(found)
  end),

  relabel = guarded(function()
    Body.relabel()
    return ok({name = Body.name()})
  end),

  craftable = guarded(function(argument)
    local body = Body.get()
    if not body then return fail("no body in the world") end
    local listed, total = Craft.craftable(body, argument.limit)
    return ok({craftable = listed, total = total})
  end),

  set_personalities = guarded(function(argument)
    local shared = Body.shared()
    shared.personalities = argument.personalities or {}
    storage.crew.personalities = shared.personalities
    if storage.mate then storage.mate.personalities = shared.personalities end
    return ok({known = #(argument.personalities or {})})
  end),

  personality = guarded(function(argument)
    if argument.primary ~= nil or argument.secondary ~= nil then
      local selected, err = Personality.choose(argument.primary, argument.secondary)
      if not selected then return fail(err) end
    end
    if argument.name then
      local adopted = Personality.adopt(argument.name, argument.slot)
      if not adopted then return fail("no personality called " .. argument.name) end
      return ok({adopted = adopted.name, slot = argument.slot or "primary"})
    end
    local primary, secondary = Personality.current(), Personality.second()
    return ok({
      primary = primary and primary.name or nil,
      secondary = secondary and secondary.name or nil,
      known = Personality.known(),
    })
  end),

  catalogue = guarded(function()
    return ok({directives = (storage.crew or {}).catalogue or {}})
  end),

  carrying = guarded(function()
    local body = Body.get()
    if not body then return fail("no body in the world") end
    local inventory = body.get_main_inventory()
    local carried = {}
    for _, item in pairs(inventory and inventory.get_contents() or {}) do
      carried[#carried + 1] = {name = item.name, count = item.count}
    end
    return ok({carrying = carried, reach = body.build_distance})
  end),

  screenshot = guarded(function(argument)
    local shot = Senses.screenshot(argument)
    if shot.error then return fail(shot.error) end
    return ok(shot)
  end),
}

remote.add_interface("crewmate", interface)

-- Same thing from inside the game, so the mod is testable without the bridge.
local function normalise(name)
  return (name or ""):lower():gsub("%s+", "-")
end

-- Handing things over. A player cannot open another character's inventory, so
-- this is the honest substitute: your items, moved from your pockets to its.
local function hand_over(player, parameter)
  local body = Body.get()
  if not body then
    reply(player, "[Crew] I have no body here -- /crew come first.")
    return
  end
  local name, count = parameter:match("^(%S+)%s*(%d*)$")
  name = normalise(name)
  if not name or not prototypes.item[name] then
    reply(player, "[Crew] I do not know an item called '" .. tostring(name) .. "'.")
    return
  end

  local inventory = player.get_main_inventory()
  local available = inventory and inventory.get_item_count(name) or 0
  if available == 0 then
    reply(player, "[Crew] you are not carrying any " .. name .. ".")
    return
  end
  local wanted = tonumber(count) or available
  wanted = math.min(wanted, available)

  local moved = body.insert{name = name, count = wanted}
  if moved == 0 then
    reply(player, "[Crew] my pockets are full.")
    return
  end
  inventory.remove{name = name, count = moved}
  reply(player, string.format("[Crew] thanks -- %d %s.", moved, name))
end

local function hand_back(player, parameter)
  local body = Body.get()
  if not body then return end
  local inventory = body.get_main_inventory()
  if not inventory then return end
  local name = normalise((parameter or ""):match("^%S+") or "")
  local given = 0
  for _, stack in pairs(inventory.get_contents()) do
    if name == "" or stack.name == name then
      local moved = player.insert{name = stack.name, count = stack.count}
      inventory.remove{name = stack.name, count = moved}
      given = given + moved
    end
  end
  reply(player, string.format("[Crew] handed back %d items.", given))
end

-- /crew do queues a directive by name. Nothing here knows what the directives
-- are; the bridge polls for these and does the rest.
-- Whether the game has unlocked everything a directive depends on. The recipes
-- carry the answer already: a recipe is disabled until its research is done.
local function unlocked(force, entry)
  for _, recipe in pairs(entry.requires or {}) do
    local known = force.recipes[recipe]
    if not known or not known.enabled then return false, recipe end
  end
  return true
end

-- What there is to build. Layout belongs in blueprints -- the game generates
-- and validates those, and hand-written coordinates do not survive rotation or
-- fluid alignment -- so blueprint-backed directives are what this offers first
-- and what `-bp` narrows it to. Single items stay possible because sometimes a
-- furnace is just a furnace.
local function request_building(player, parameter)
  storage.crew = storage.crew or {}
  local catalogue = storage.crew.catalogue or {}
  local rest = parameter or ""
  local blueprints_only = rest:match("%-bp") ~= nil
  local item = normalise((rest:gsub("%-bp", "")):match("^%s*(%S*)") or "")

  if item ~= "" then
    storage.crew.requests = storage.crew.requests or {}
    table.insert(storage.crew.requests,
      {directive = "build", parameters = {item = item}, player = player.name})
    reply(player, string.format("[Crew] right -- making a %s and putting it down.", item))
    return
  end

  local offered = 0
  reply(player, "[Crew] blueprints I can lay down:")
  for _, entry in ipairs(catalogue) do
    if entry.blueprint then
      local available, missing = unlocked(player.force, entry)
      if available then
        offered = offered + 1
        reply(player, string.format("  /crew do %s  --  %s", entry.name, entry.title or ""))
      else
        reply(player, string.format("  %s  --  needs %s", entry.name, missing))
      end
    end
  end
  if offered == 0 then
    reply(player, "  (none yet -- a directive with a blueprint in it shows up here)")
  end
  if blueprints_only then return end

  local body = Body.get()
  if not body then
    reply(player, "[Crew] /crew come and I will tell you what else I can put down.")
    return
  end
  -- Anything placeable it could actually make right now. Not a catalogue of
  -- every entity in the game: only what hands and what is in reach can produce.
  local listed, total = Craft.craftable(body, 12)
  local placeable = {}
  for _, entry in ipairs(listed) do
    if prototypes.entity[entry.name] then placeable[#placeable + 1] = entry end
  end
  if #placeable > 0 then
    reply(player, "[Crew] single things I can make and place:")
    for _, entry in ipairs(placeable) do
      reply(player, string.format("  /crew do build %s  --  %s", entry.name, entry.needs))
    end
    if total > #placeable then
      reply(player, string.format("  ...and %d more I can make; name any of them.", total - #placeable))
    end
  end
  reply(player, "[Crew] /crew do build -bp  --  blueprints only")
end

local function request_directive(player, parameter, parameters)
  storage.crew = storage.crew or {}
  local catalogue = storage.crew.catalogue or {}

  local name = normalise((parameter or ""):match("^%S+") or "")
  if name == "build" then
    return request_building(player, (parameter or ""):gsub("^%s*%S+%s*", "", 1))
  end
  if name == "" then
    if #catalogue == 0 then
      reply(player, "[Crew] I have no directives loaded -- is the bridge running?")
      return
    end
    local locked = {}
    reply(player, "[Crew] I know how to:")
    for _, entry in pairs(catalogue) do
      local available, missing = unlocked(player.force, entry)
      if available then
        reply(player, string.format("  /crew do %s  --  %s", entry.name, entry.title or ""))
      else
        locked[#locked + 1] = string.format("%s (needs %s)", entry.name, missing)
      end
    end
    if #locked > 0 then
      reply(player, "[Crew] not yet: " .. table.concat(locked, ", "))
    end
    return
  end

  local known = false
  for _, entry in pairs(catalogue) do
    if entry.name == name then
      known = true
      local available, missing = unlocked(player.force, entry)
      if not available then
        reply(player, string.format("[Crew] %s needs %s, which is not unlocked yet.", name, missing))
        return
      end
    end
  end
  if not known and #catalogue > 0 then
    reply(player, "[Crew] I do not know a directive called '" .. name .. "'. Try /crew do.")
    return
  end

  storage.crew.requests = storage.crew.requests or {}
  table.insert(storage.crew.requests,
    {directive = name, player = player.name, tick = game.tick, parameters = parameters})
  reply(player, "[Crew] right -- " .. name .. ". Give me a moment to work out where.")
end

-- /crew mine coal 200 is /crew do mine-coal with an amount: the common case
-- deserves the shorter sentence.
-- What people actually type, against what the game calls it.
local ORE_NAMES =
{
  iron = "iron-ore",
  copper = "copper-ore",
  ["iron-ore"] = "iron-ore",
  ["copper-ore"] = "copper-ore",
  coal = "coal",
  stone = "stone",
  wood = "wood",
  tree = "wood",
  trees = "wood",
}

local function request_mining(player, parameter)
  local resource, amount = parameter:match("^(%S*)%s*(%d*)$")
  resource = normalise(resource or "")
  if resource == "" then
    reply(player, "[Crew] mine what? Try /crew mine iron 200. I know coal, iron, copper, stone and wood.")
    return
  end

  local parameters = {}
  if tonumber(amount) then parameters.amount = tonumber(amount) end

  local wanted = ORE_NAMES[resource] or resource
  local catalogue = (storage.crew or {}).catalogue or {}
  for _, entry in pairs(catalogue) do
    if entry.name == "mine-" .. wanted then
      return request_directive(player, "mine-" .. wanted, parameters)
    end
  end

  -- Anything else minable still works: gather takes the name straight.
  parameters.resource = wanted
  reply(player, "[Crew] no set job for " .. wanted .. "; I will go and dig some anyway.")
  request_directive(player, "gather", parameters)
end

-- /crew make stone-furnace 2, or /crew make furnace: short names people use for
-- the handful of things worth hand-making early.
local ITEM_NAMES =
{
  furnace = "stone-furnace",
  ["stone-furnace"] = "stone-furnace",
  smelter = "stone-furnace",
  chest = "wooden-chest",
  box = "wooden-chest",
  belt = "transport-belt",
  inserter = "inserter",
  drill = "burner-mining-drill",
  ["burner-drill"] = "burner-mining-drill",
  axe = "iron-axe",
  pole = "small-electric-pole",
  pipe = "pipe",
  lab = "lab",
}

local function request_making(player, parameter)
  local item, count = parameter:match("^(%S*)%s*(%d*)$")
  item = normalise(item or "")
  if item == "" then
    -- Same manners as /crew do with nothing after it: say what is on offer.
    local body = Body.get()
    if not body then
      reply(player, "[Crew] I have no body here -- /crew come first.")
      return
    end
    local listed, total = Craft.craftable(body, 24)
    reply(player, string.format("[Crew] I can make %d things by hand from what I can dig up:", total))
    for _, entry in pairs(listed) do
      reply(player, string.format("  /crew make %s  --  %s", entry.name, entry.needs))
    end
    if total > #listed then
      reply(player, string.format("  ...and %d more; name any of them.", total - #listed))
    end
    reply(player, "[Crew] short names work too: furnace, chest, belt, pole, drill.")
    return
  end
  local parameters = {item = ITEM_NAMES[item] or item}
  if tonumber(count) then parameters.count = tonumber(count) end
  request_directive(player, "make", parameters)
end

local HELP =
{
  "Just talk to me in chat -- 'make me five furnaces', 'get the research going'. These commands do the same thing:",
  "/crew come       -- I show up and follow you; no class needed",
  "/crew research   -- take the research you queued: make its science and carry it to the labs",
  "/crew build <item> [n] -- gather what it takes, make n and put them down by you",
  "/crew stop       -- stop whatever I am doing and wait for you",
  "/crew status     -- where I am and what I am doing",
  "/crew aim        -- the technology my class would work towards, and why",
  "/crew auto [on|off] -- let my class pick research and chores by itself (off by default)",
  "/crew            -- the classes I can be (flavour only)",
  "/crew do build   -- what I can build; add -bp for blueprints only",
  "/crew pin [off] -- mark me on the map so you can find me",
  "/crew take <item> [n]  -- hand me some of your items",
  "/crew give [item]      -- hand them back",
  "/crew do [directive]   -- list directives, or carry one out",
  "/crew mine <ore> [n]   -- go and hand-mine some ore",
  "/crew make [thing] [n] -- list what I can make, or make one",
  "/crew personality [who] [second] -- who I am; first decides, second fills in",
}

local function run_command(command)
  local player = game.get_player(command.player_index)
  if not player then return end
  local parameter = command.parameter or ""
  Voice.record("command", parameter, {player = player.name})
  local verb, rest = parameter:match("^(%S*)%s*(.*)$")

  if verb == "help" then
    for _, line in ipairs(HELP) do reply(player, line) end
    return
  end

  -- Bare `/crew` is the menu, not a command. It reports nothing and starts
  -- nothing: the first thing anyone needs is the list of classes to pick from.
  if verb == "" then
    local known = {}
    for _, entry in pairs(Personality.known()) do known[#known + 1] = entry end
    table.sort(known, function(a, b) return a.name < b.name end)
    if #known == 0 then
      reply(player, "[Crew] no classes loaded yet -- is the bridge running?")
      return
    end
    reply(player, "[Crew] classes I can be:")
    for _, entry in ipairs(known) do
      reply(player, string.format("  %s  --  %s", entry.name, entry.description or entry.title or entry.name))
    end
    reply(player, "[Crew] a class is flavour and voice only; I act on what you tell me either way.")
    reply(player, "[Crew] just say what you want in chat, or /crew come, /crew research, /crew build <item>, /crew stop")
    reply(player, "[Crew] /crew status  --  what I am doing;  /crew help  --  everything else")
    return
  end

  if verb == "come" then
    -- No names needed: this summons a body. A class may still be named, as a
    -- voice and nothing more.
    local first, second = rest:match("^(%S*)%s*(%S*)$")
    local argument = {player = player.index}
    if first and first ~= "" then
      argument.primary, argument.secondary = normalise(first), normalise(second)
    end
    local result = helpers.json_to_table(interface.summon(argument))
    if not result.ok then
      Body.say(tostring(result.error), "reply")
      return
    end
    local primary, secondary = result.result.primary, result.result.secondary
    Body.say(primary
      and (secondary and (primary .. " with a bit of " .. secondary .. " here -- on my way.")
        or (primary .. " here -- on my way."))
      or "on my way.", "reply")
    return
  end

  -- Everything a person can direct goes through the same interface calls the
  -- bridge makes for ordinary chat, and every answer is said in the shared chat.
  local function direct(call, argument)
    argument.player = player.name
    local result = helpers.json_to_table(interface[call](argument))
    if not result.ok then Body.say(tostring(result.error), "reply") end
  end

  if verb == "stop" then return direct("job_stop", {}) end
  if verb == "research" then return direct("job_research", {}) end

  if verb == "auto" then
    local word = rest:match("^(%S*)") or ""
    if word == "on" or word == "off" then
      Personality.set_auto(word == "on")
      Body.say(word == "on"
        and "auto is on -- my class may pick research and chores by itself. /crew auto off to stop that."
        or "auto is off -- I do only what I am told.", "reply")
    else
      Body.say(Personality.auto() and "auto is on." or "auto is off -- I wait for direction.", "reply")
    end
    return
  end

  if verb == "build" then
    local first, second = rest:match("^(%S*)%s*(%S*)$")
    local item, count = first, second
    if tonumber(first) then item, count = second, first end
    item = (normalise(item or ""))
    if item == "" then return request_building(player, "") end
    return direct("job_build", {item = ITEM_NAMES[item] or item, count = tonumber(count)})
  end

  if verb == "take" then return hand_over(player, rest) end
  if verb == "give" then return hand_back(player, rest) end
  if verb == "do" then return request_directive(player, rest) end

  -- What /crew research used to be: what the class would go after, and why. The
  -- verb now directs the crewmate to feed the queue you made, so this is `aim`.
  if verb == "aim" then
    local aim = Personality.aim()
    if not aim then
      reply(player, "[Crew] nothing picked out yet -- my class only picks a goal when /crew auto is on.")
      return
    end
    local towards = (aim.goal == aim.step) and "" or (", on the way to " .. aim.goal)
    reply(player, string.format("[Crew] working towards %s%s (%s's path).", aim.step, towards, aim.by))
    reply(player, aim.trigger and string.format("  it unlocks by %s, not by research.", aim.trigger)
      or "  researching it now.")
    local current = player.force.current_research
    if current then
      reply(player, string.format("  lab: %s, %d%% done",
        current.name, player.force.research_progress * 100))
    end
    return
  end

  if verb == "pin" then
    local wanted = not (rest:match("off") or rest:match("none") or rest:match("no"))
    local on = Body.pin_enabled(wanted)
    reply(player, on and "[Crew] pinned on your map -- look for the C."
      or "[Crew] pin off; you will have to keep track of me yourself.")
    return
  end
  if verb == "mine" then return request_mining(player, rest) end
  if verb == "make" then return request_making(player, rest) end

  if verb == "personality" or verb == "who" then
    local first, second = rest:match("^(%S*)%s*(%S*)$")
    first, second = normalise(first or ""), normalise(second or "")

    if first == "" then
      local primary, secondary = Personality.current(), Personality.second()
      if primary then
        reply(player, string.format("[Crew] I am %s%s. %s",
          primary.title or primary.name,
          secondary and (", with a bit of " .. (secondary.title or secondary.name)) or "",
          (primary.voice or {}).greeting or ""))
      else
        reply(player, "[Crew] nobody in particular -- I just do as I am told.")
      end
      for _, entry in pairs(Personality.known()) do
        reply(player, string.format("  %s  --  %s", entry.name, entry.title or ""))
      end
      reply(player, "[Crew] /crew personality <who> [second]  --  the first one decides, the second fills in")
      reply(player, "[Crew] /crew personality none  --  back to doing only what I am told")
      return
    end

    if first == "none" then
      Personality.forget()
      reply(player, "[Crew] right, I will just do as I am told.")
      return
    end

    if second ~= "" and second ~= "none" then
      local selected, err = Personality.choose(first, second)
      if not selected then reply(player, "[Crew] " .. err); return end
    end
    local primary = Personality.adopt(first, "primary")
    if not primary then
      reply(player, "[Crew] I do not know a personality called '" .. first .. "'.")
      return
    end
    if second ~= "" and second ~= "none" then
      if not Personality.adopt(second, "secondary") then
        reply(player, "[Crew] I do not know a personality called '" .. second .. "'.")
      end
    elseif second == "none" then
      Personality.forget("secondary")
    end

    local secondary = Personality.second()
    reply(player, "[Crew] " .. ((primary.voice or {}).greeting or ("I am " .. (primary.title or primary.name) .. " now.")))
    if secondary then
      reply(player, string.format("[Crew] ...with %s as a sideline.", secondary.title or secondary.name))
    end
    return
  end

  if verb ~= "status" and verb ~= "where" then
    reply(player, string.format("[Crew] I do not know '%s'. /crew for classes, /crew help for commands.", verb))
    return
  end

  local state = Senses.status()
  if state.body and state.body.missing then
    reply(player, "[Crew] no body in the world -- say 'come here' or /crew come.")
    return
  end
  reply(player, string.format("[Crew] %s at %.0f,%.0f, %s.",
    state.body.surface, state.body.position.x, state.body.position.y, state.body.doing))
  local job = Job.status()
  if job.state ~= "idle" then
    reply(player, string.format("[Crew] job: %s%s.", job.kind,
      job.item and (" " .. tostring(job.count) .. " " .. job.item) or (job.tech and (" " .. job.tech) or "")))
  else
    reply(player, "[Crew] no job -- waiting for direction" .. (Personality.auto() and " (auto is on)." or "."))
  end
  local aim = Personality.aim()
  if aim then
    reply(player, string.format("[Crew] aim: %s%s.", aim.step,
      aim.goal ~= aim.step and (", on the way to " .. aim.goal) or ""))
  end
  local plan = Plan.status()
  if plan.state and plan.state ~= "idle" then
    reply(player, string.format("[Crew] directive %s: %s, step %d of %d%s",
      plan.name, plan.state, plan.step or 0, plan.steps or 0,
      plan.error and (" -- " .. plan.error) or ""))
  end
end

-- Asking for a body in plain chat. This is the one thing the mod itself
-- understands from ordinary chat, and only while there is no body: the bridge
-- may not be running, and "come here" is how everything else begins. Everything
-- else a player says is the bridge's to interpret. A fixed list, not a parser.
local SUMMON_PHRASES =
{
  ["come here"] = true, ["crew come"] = true, ["crew come here"] = true,
  ["come here crew"] = true, ["summon crew"] = true, ["crew summon"] = true,
  ["summon"] = true, ["crew spawn"] = true, ["spawn crew"] = true,
  ["crew join me"] = true, ["crew where are you"] = true,
}

local function plain(message)
  local text = tostring(message or ""):lower():gsub("[^%a%s]", " "):gsub("%s+", " ")
  return (text:gsub("^ ", ""):gsub(" $", ""))
end

Senses.chat_hook = function(player, message)
  if Body.get() then return false end
  if not SUMMON_PHRASES[plain(message)] then return false end
  local body, err = Body.ensure(player.force)
  if not body then
    Body.say("I cannot come: " .. tostring(err), "reply")
    return true
  end
  Body.follow(player)
  Body.say("on my way.", "reply")
  return true
end

-- Two names for the same thing: /agent is what it is, /crew is what the fingers
-- already know.
commands.add_command("crew", "Crew: /crew help for what it understands.", run_command)
commands.add_command("agent", "Crew, under its other name.", run_command)

script.on_init(function()
  storage.crew = {}
  storage.mate = {}
  storage.bodies = {crew = storage.crew, mate = storage.mate}
end)

-- A body that outlives a save/load is the whole point, but a save made before
-- the mod was added will not have one yet.
-- A sign saying "mining coal 28/100" outlives the directive that drew it if the
-- server stops mid-job, and then hangs over him forever afterwards.
local function tidy_up()
  Body.each(function()
    Body.relabel() -- picks up a rename, among anything else that changed
    local plan = Plan.status()
    if plan.state ~= "running" then Body.sign(nil) end
  end)
end

script.on_configuration_changed(tidy_up)

-- Deliberately NOT script.on_load: registering an event handler there leaves the
-- client with a different set of registrations than the save recorded, and
-- Factorio refuses the join with a script-event-mismatch. The tidying happens on
-- the first tick of the handler that is always registered instead -- see plan.lua.
Plan.on_first_tick(tidy_up)

return interface
