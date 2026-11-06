-- A personality is a bias, not a brain: which research it leans on, and what it
-- does with itself when nobody has asked for anything. It lives in a data file
-- like a directive, and everything it decides is decided here, in the game, on
-- the game's own clock.

local Body = require("script.body")
local Conditions = require("script.conditions")
local Voice = require("script.voice")
local Craft = require("script.craft")

local Personality = {}

local ORDER_GAP = 60 * 30 -- never volunteer more than twice a minute
local PURSUE_GAP = 60 * 60 -- how long to let a queued pursuit get started before asking again

local function crew()
  storage.crew = storage.crew or {}
  return storage.crew
end

function Personality.known()
  return crew().personalities or {}
end

-- Two slots, and they are not equal: the primary decides, the secondary fills in
-- when the primary has nothing to say. A Sparks who scouts between jobs is a
-- different crewmate from a Scout who keeps the lights on.
function Personality.slots()
  local state = crew()
  state.personality = state.personality or {}
  return state.personality
end

local function find(name)
  for _, entry in pairs(Personality.known()) do
    if entry.name == name then return entry end
  end
end

function Personality.current()
  return find(Personality.slots().primary or "")
end

function Personality.second()
  return find(Personality.slots().secondary or "")
end

-- Nothing here is ever required to act. A personality is flavour and voice, and
-- the opt-in "auto" mode below is the only place it turns into work. Summoning,
-- building and researching all work with no personality chosen at all.
--
-- Automatic work is OFF by default: the crewmate waits for direction. Turning it
-- on is an explicit act (/crew auto on), and only then do the research path and
-- standing orders below do anything.
function Personality.auto()
  return crew().auto == true
end

function Personality.set_auto(enabled)
  crew().auto = enabled == true
  return crew().auto
end

-- Validate both slots before changing either: a typo must not half-apply a pair.
-- No primary at all means "leave the personality alone", not an error.
function Personality.choose(primary, secondary)
  if not primary or primary == "" then
    if secondary and secondary ~= "" then
      return nil, "a secondary needs a primary: /crew come <primary> <secondary>"
    end
    return true
  end
  if not find(primary) then return nil, "no personality called '" .. primary .. "'" end
  if secondary == "" then secondary = nil end
  if secondary then
    if not find(secondary) then return nil, "no personality called '" .. secondary .. "'" end
    if primary == secondary then return nil, "primary and secondary must be different personalities" end
  end
  local state = crew()
  state.personality = {primary = primary, secondary = secondary}
  state.aim_said, state.aim, state.orders_at = nil, nil, nil
  return true
end

-- Primary first, then secondary: the order everything else here reads them in.
function Personality.both()
  local order = {}
  local primary, secondary = Personality.current(), Personality.second()
  if primary then order[#order + 1] = primary end
  if secondary and (not primary or secondary.name ~= primary.name) then
    order[#order + 1] = secondary
  end
  return order
end

function Personality.adopt(name, slot)
  local entry = find(name)
  if not entry then return nil end
  local slots = Personality.slots()
  slots[slot or "primary"] = name
  if slot ~= "secondary" and slots.secondary == name then slots.secondary = nil end
  local state = crew()
  state.aim_said, state.aim, state.orders_at = nil, nil, nil
  return entry
end

function Personality.forget(slot)
  local slots = Personality.slots()
  if slot then
    slots[slot] = nil
  else
    slots.primary, slots.secondary = nil, nil
  end
end

-- Walk up a technology's prerequisites to the first thing that can actually be
-- researched now. A path in a file can name the destination and skip the middle.
-- A path names where a class is going, not how it gets there. This works out
-- the how: walk down from the destination to the first thing researchable now.
--
-- Two things matter. Prerequisites arrive in a dictionary and `pairs` has no
-- defined order, so picking a branch unsorted makes the announced next step
-- differ between runs on the same save -- the exact flavour of bug this project
-- has been bitten by before. And a blocked branch is not a blocked technology:
-- electric-energy-distribution-1 needs two things, and giving up at the first
-- unreachable one hides the second, which may be reachable right now.
local function researchable(force, name, depth)
  local technology = force.technologies[name]
  if not technology or technology.researched or not technology.enabled then return nil end
  if depth > 12 then return nil end
  local pending = {}
  for label, prerequisite in pairs(technology.prerequisites) do
    if not prerequisite.researched then pending[#pending + 1] = label end
  end
  table.sort(pending)
  for _, label in ipairs(pending) do
    local earlier = researchable(force, label, depth + 1)
    if earlier then return earlier end
  end
  if #pending > 0 then return nil end
  return technology
end

-- Put the next thing on its path into an empty research queue, and say why.
--
-- Some of the early tree is not queueable at all: in Space Age steam power is
-- unlocked by crafting fifty iron plates, not by researching anything. Those get
-- said out loud rather than silently skipped -- knowing the next step is a job for
-- somebody is the whole point of having an opinion about research.
local function trigger_of(technology)
  local prototype = prototypes.technology[technology.name]
  return prototype and prototype.research_trigger
end

local function describe_trigger(trigger)
  if trigger.type == "craft-item" then
    return string.format("crafting %d %s", trigger.count or 1, trigger.item and trigger.item.name or "something")
  elseif trigger.type == "mine-entity" then
    return string.format("mining %s", trigger.entity or "something")
  elseif trigger.type == "craft-fluid" then
    return string.format("making %d %s", trigger.amount or 1, trigger.fluid or "fluid")
  elseif trigger.type == "build-entity" then
    return string.format("building %s", trigger.entity and trigger.entity.name or "something")
  end
  return "doing something in particular"
end

-- A technology unlocked by crafting is not a thing to mention and walk away
-- from; it is a job. The trigger already says exactly what job -- fifty iron
-- plates, ten copper -- and `make` already knows how to dig for what a recipe
-- needs. So turn the decision into the directive that satisfies it, rather than
-- announcing the next step and standing still next to it.
-- What the body is working towards, as opposed to what it is doing this
-- minute. The path entry is the destination; the technology is the step of it
-- that can be had next, and the two are often not the same -- "digging iron"
-- means nothing without "towards steam power" next to it.
local function set_aim(state, personality, goal, technology, trigger)
  local aim = personality.name .. ":" .. technology.name
  state.aim =
  {
    by = personality.name,
    goal = goal,
    step = technology.name,
    trigger = trigger and describe_trigger(trigger) or nil,
  }
  if state.aim_said == aim then return end
  state.aim_said = aim
  local towards = (goal == technology.name) and "" or (", on the way to " .. goal)
  if trigger then
    Body.say(string.format("working towards %s%s -- it unlocks by %s, not by research.",
      technology.name, towards, describe_trigger(trigger)), "goal", "aim:" .. aim)
  else
    Body.say(string.format("working towards %s%s -- researching it now.",
      technology.name, towards), "goal", "aim:" .. aim)
  end
end

-- The current target, for anyone who wants to ask rather than wait to be told.
function Personality.aim()
  return crew().aim
end

-- The technology being chased by a queued directive, if any.
function Personality.pursuing()
  return crew().pursuing
end

local function pursue(state, technology, trigger, personality, plan_running)
  if plan_running then return false end
  if state.pursuing == technology.name and state.pursued_at
    and game.tick - state.pursued_at < PURSUE_GAP then
    return true -- already asked for, and it has not had time to start
  end
  local body = Body.get()
  if not body then return false end
  local directive, parameters
  if trigger.type == "craft-item" and trigger.item then
    local item, count = trigger.item.name, trigger.count or 1
    if Craft.hand_makable(body.force, item) then
      directive = "make"
      parameters = {item = item, count = count}
      -- A hand-craftable lab still needs plates. Use the existing smelting
      -- directive for one missing ingredient, then reconsider the same research
      -- goal with the new inventory. No separate recipe planner is needed.
      local needs = Craft.requirements(body, item, count)
      if needs and #needs.cannot_make > 0 then
        local missing = needs.cannot_make[1] -- requirements are sorted by name
        local recipe, ore = Craft.smelting(body.force, missing.name)
        if not (recipe and ore and Craft.MINEABLE[ore]) then return false end
        directive = "smelt"
        -- requirements counts the shortage; smelt counts the final pocket total.
        parameters = {ore = ore, plate = missing.name,
          count = Craft.carrying(body, missing.name) + missing.count}
        Body.say(string.format("%s needs %s first -- smelting towards %d in my pockets.",
          item, missing.name, parameters.count), "goal", "ingredient:" .. item .. ":" .. missing.name)
      end
    else
      -- Iron plate is smelted, never crafted, so hands alone can never satisfy
      -- this trigger and `make` would stop at its first step every time. If a
      -- furnace can produce it, go the long way instead: dig the ore, build the
      -- furnace, feed it. Only if nothing can make it is it left unpursued, so
      -- the loop falls through to something this body can actually be sent after.
      local recipe, ore = Craft.smelting(body.force, item)
      if not (recipe and ore) then return false end
      directive = "smelt"
      parameters = {ore = ore, plate = item, count = count}
    end
  elseif trigger.type == "mine-entity" and trigger.entity then
    directive = "gather"
    parameters = {resource = trigger.entity, kind = "name", amount = 1}
  end
  if not directive then return false end
  state.pursuing = technology.name
  state.pursued_at = game.tick
  state.requests = state.requests or {}
  Voice.record("pursue_research", technology.name,
    {personality = personality.name, directive = directive, parameters = parameters})
  table.insert(state.requests, {
    directive = directive,
    parameters = parameters,
    player = personality.name,
    standing = true,
  })
  return true
end

function Personality.steer_research(force, plan_running)
  -- Never touches the research queue unless the player opted in to auto mode.
  if not Personality.auto() then return end
  if force.current_research or not force.research_enabled then return end
  local state = crew()
  -- Once the technology being chased is in, stop chasing it.
  if state.pursuing then
    local chased = force.technologies[state.pursuing]
    if chased and chased.researched then state.pursuing, state.pursued_at = nil, nil end
  end

  local aimed = false
  for _, personality in ipairs(Personality.both()) do
    for _, wanted in ipairs(personality.research_path or {}) do
      local technology = researchable(force, wanted, 0)
      if technology then
        local trigger = trigger_of(technology)
        if trigger then
          if not aimed then
            set_aim(state, personality, wanted, technology, trigger)
            aimed = true
          end
          -- The first personality that wants something it can actually be sent
          -- after has decided. Falling through to the next one here is what let
          -- the secondary pick the technology whenever the primary's next step
          -- happened to be a crafting trigger rather than a lab research.
          if pursue(state, technology, trigger, personality, plan_running) then
            return technology.name
          end
        elseif force.add_research(technology.name) then
          if not aimed then set_aim(state, personality, wanted, technology, nil) end
          return technology.name
        end
      end
    end
  end
end

-- When nothing has been asked of it, do what it would do anyway. The order is
-- queued like any other request, so the same path runs it.
function Personality.standing_orders(force, plan_running)
  if not Personality.auto() then return end
  if plan_running then return end

  local state = crew()
  if state.orders_at and game.tick - state.orders_at < ORDER_GAP then return end

  for _, personality in ipairs(Personality.both()) do
    for _, order in ipairs(personality.standing_orders or {}) do
      local due = not order.every or not state.order_last or not state.order_last[order.directive]
        or game.tick - state.order_last[order.directive] >= order.every * 60
      -- A standing order is a condition as much as a timer: Sparks only goes for
      -- coal when it is short of coal.
      local body = Body.get()
      local wanted = false
      if body then wanted = Conditions.hold({}, body, order["when"]) end
      if due and wanted then
        state.order_last = state.order_last or {}
        state.order_last[order.directive] = game.tick
        state.orders_at = game.tick
        state.requests = state.requests or {}
        Voice.record("standing_order", order.directive, {personality = personality.name, parameters = order.parameters})
        table.insert(state.requests, {
          directive = order.directive,
          parameters = order.parameters,
          player = personality.name,
          standing = true,
        })
        return order.directive
      end
    end
  end
end

return Personality
