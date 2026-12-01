-- A job is what the player asked for, followed through to the end.
--
-- It is deliberately thin. There is no planner here: the arithmetic of "what does
-- this take" is Craft.requirements, the digging is `make`, the plates are
-- `smelt`, and the placing is `build`. A job only looks at what is still missing,
-- asks the bridge for the next of those directives through the same request
-- queue /crew do uses, and looks again when that one is over. When something
-- cannot be had by hand it says exactly what, and stops.
--
-- Nothing starts here by itself. A job exists only because a player (or the chat
-- agent acting on a player's words) called Job.build or Job.research.

local Body = require("script.body")
local Craft = require("script.craft")
local Hands = require("script.hands")
local Voice = require("script.voice")

local Job = {}
local Plan

-- Plan loads Job while control.lua is parsed. Wire its cancellation entry point
-- after Plan has finished loading; Factorio forbids require during a tick.
function Job.set_plan(plan)
  Plan = plan
end

-- The bridge polls every couple of seconds; this is how long to wait for it to
-- pick a request up before deciding it is not running.
local AWAIT_START = 60 * 45
-- Science packs carried to the labs per trip. Large researches go in rounds so
-- the pockets never hold more than a trip's worth.
local CHUNK = 50
local MAX_COUNT = 200
local MAX_SMELTS = 12
local MAX_ROUNDS = 400

local function crew()
  storage.crew = storage.crew or {}
  return storage.crew
end

-- Everything a job says goes to the shared chat, never to one player's console:
-- the person who asked may not be the only one watching.
local function say(message)
  Body.say(message, "reply")
end

local function describe(job)
  if job.kind == "research" then
    return "carrying science to the labs for " .. tostring(job.tech)
  end
  if job.mode == "smelt" then
    return string.format("smelting %d %s", job.count, job.item)
  end
  return string.format("%s %d %s", job.place and "building" or "making", job.count, job.item)
end

local function queue(job, directive, parameters)
  local state = crew()
  state.requests = state.requests or {}
  table.insert(state.requests, {
    directive = directive,
    parameters = parameters,
    player = job.player or "job",
    tick = game.tick,
  })
  job.awaiting = {directive = directive, tick = game.tick}
  job.rounds = (job.rounds or 0) + 1
end

local function list_of(entries)
  local parts = {}
  for _, entry in ipairs(entries) do
    parts[#parts + 1] = string.format("%d %s", entry.count, entry.name)
  end
  return table.concat(parts, ", ")
end

-- What stands between the body and `count` more of `item`, one step at a time:
-- "ready" when hands can do it from pockets plus digging, "smelt" when a plate
-- has to come out of a furnace first, or nil and the exact thing that cannot be
-- had. Plates are only ever smelted from ore the body can dig itself.
local function prepare(body, item, count)
  local needs, why = Craft.requirements(body, item, count, true)
  if not needs then return nil, why end
  if #needs.cannot_make == 0 then return "ready", needs end

  local missing = needs.cannot_make[1] -- sorted by name, so the order is stable
  local recipe, ore = Craft.smelting(body.force, missing.name)
  if not (recipe and ore and Craft.MINEABLE[ore]) then
    return nil, string.format("%s needs %s, and I can neither make that by hand nor smelt it from anything I can dig up",
      item, list_of(needs.cannot_make))
  end
  return "smelt", {
    ore = ore,
    plate = missing.name,
    -- requirements counts the shortage; smelt counts the final pocket total.
    count = Craft.carrying(body, missing.name) + missing.count,
  }, missing.count
end

function Job.status()
  local job = crew().job
  if not job then
    local last = crew().last_research
    if last then
      -- A job may finish after stocking an unpowered lab. Report completion
      -- only when the force has actually researched its target, even if that
      -- happens after the delivery job has become idle.
      local tech = game.forces.player.technologies[last.tech]
      if tech and tech.researched and not last.researched then
        last = {tech = last.tech, researched = true, outcome = "researched", tick = game.tick}
      end
    end
    return {state = "idle", last_research = last}
  end
  return {
    state = "running",
    kind = job.kind,
    item = job.item,
    count = job.count,
    tech = job.tech,
    waiting_on = job.awaiting and job.awaiting.directive or nil,
    rounds = job.rounds or 0,
  }
end

function Job.active()
  return crew().job ~= nil
end

-- Give up on the current job and say why. Always leaves the body idle.
function Job.abort(message)
  local state = crew()
  local job = state.job
  if job and job.kind == "research" then
    local tech = game.forces.player.technologies[job.tech]
    state.last_research = {tech = job.tech, researched = tech and tech.researched or false,
      outcome = "stopped", reason = message, tick = game.tick}
  end
  state.job = nil
  local plan = state.plan
  if plan and plan.state == "running" then Plan.cancel() end
  if job then say(message .. " I have stopped and I am waiting for direction.") end
end

local function finish(job, message)
  local state = crew()
  if job.kind == "research" then
    local tech = game.forces.player.technologies[job.tech]
    state.last_research = {tech = job.tech, researched = tech and tech.researched or false,
      outcome = tech and tech.researched and "researched" or "supplied", tick = game.tick}
  end
  state.job = nil
  say(message)
end

local function drop_current()
  local state = crew()
  local previous = state.job
  if previous and previous.kind == "research" then
    local tech = game.forces.player.technologies[previous.tech]
    state.last_research = {tech = previous.tech, researched = tech and tech.researched or false,
      outcome = "interrupted", tick = game.tick}
  end
  state.job = nil
  state.requests = {}
  local plan = state.plan
  if plan and plan.state == "running" then Plan.cancel() end
end

-- /crew stop, spoken or typed. Interrupts a job and whatever directive it is
-- running; either way the crewmate ends up standing still and waiting.
function Job.stop()
  local state = crew()
  local job = state.job
  local plan = state.plan
  local running = plan and plan.state == "running"
  drop_current()
  if Body.get() then Body.halt() end
  if job then
    say("stopped " .. describe(job) .. ". Waiting for direction.")
  elseif running then
    say("stopped. Waiting for direction.")
  else
    say("nothing to stop -- I am already waiting for direction.")
  end
  return true
end

-- ---------------------------------------------------------------------------
-- build
-- ---------------------------------------------------------------------------

local function advance_build(job, body)
  if job.dispatched then
    if job.mode == "smelt" then
      return finish(job, string.format("done -- I am carrying %d %s.", Hands.carrying(body, job.item), job.item))
    elseif job.place then
      return finish(job, string.format("done -- %d %s put down next to you.", job.count, job.item))
    end
    return finish(job, string.format("done -- I made %d %s and I am carrying them.", job.count, job.item))
  end

  local have = Hands.carrying(body, job.item)

  if job.mode == "smelt" then
    job.dispatched = true
    local recipe, ore = Craft.smelting(body.force, job.item)
    say(string.format("smelting %s from %s -- digging, firing a furnace and waiting on it.", job.item, ore))
    queue(job, "smelt", {ore = ore, plate = job.item, count = have + job.count})
    return
  end

  local missing = job.count - have
  if missing > 0 then
    local kind, detail, short = prepare(body, job.item, missing)
    if not kind then return Job.abort(detail .. ".") end
    if kind == "smelt" then
      if (job.smelts or 0) >= MAX_SMELTS then
        return Job.abort(string.format("I keep smelting %s and still do not have enough for %s.", detail.plate, job.item))
      end
      job.smelts = (job.smelts or 0) + 1
      say(string.format("%s needs %d more %s -- smelting that first.", job.item, short, detail.plate))
      queue(job, "smelt", detail)
      return
    end
    if #detail.mine > 0 then
      say(string.format("collecting %s by hand for %d %s.", list_of(detail.mine), missing, job.item))
    end
  end

  job.dispatched = true
  if job.place then
    queue(job, "build", {item = job.item, count = job.count, near = "player", reach = 512})
  else
    queue(job, "make", {item = job.item, count = job.count, reach = 512})
  end
end

-- Said plainly and checked before anything starts: a request that cannot be done
-- by hand is refused now, not after ten minutes of digging.
function Job.build(item, count, player)
  local body = Body.get()
  if not body then return nil, "I do not have a body in the world yet." end
  item = tostring(item or ""):lower():gsub("%s+", "-")
  if item == "" then return nil, "build what? Tell me an item, like stone-furnace." end
  if not prototypes.item[item] then
    return nil, string.format("I do not know an item called %s.", item)
  end
  count = math.floor(math.max(1, math.min(tonumber(count) or 1, MAX_COUNT)))

  local job = {kind = "build", item = item, count = count, player = player, rounds = 0}
  local force = body.force
  if Craft.hand_makable(force, item) then
    local result = prototypes.item[item].place_result
    job.place = result ~= nil and result.name == item
    local missing = count - Hands.carrying(body, item)
    if missing > 0 then
      local kind, detail = prepare(body, item, missing)
      if not kind then return nil, detail .. "." end
    end
  else
    -- Not a hand recipe: a plate comes out of a furnace, which `smelt` knows how
    -- to run from ore the body digs itself. Anything else is refused outright.
    local recipe, ore = Craft.smelting(force, item)
    if recipe and ore and Craft.MINEABLE[ore] then
      job.mode = "smelt"
    else
      return nil, Craft.why_not(force, item) .. "."
    end
  end

  drop_current()
  crew().job = job
  say(string.format("right -- %s.", describe(job)))
  advance_build(job, body)
  return true
end

-- ---------------------------------------------------------------------------
-- research
-- ---------------------------------------------------------------------------

local function prerequisite_missing(tech)
  local missing = {}
  for _, prerequisite in pairs(tech.prerequisites) do
    if not prerequisite.researched then missing[#missing + 1] = prerequisite.name end
  end
  table.sort(missing)
  return missing[1]
end

local function researchable(tech)
  return not tech.researched and tech.enabled and not tech.prototype.research_trigger
    and not prerequisite_missing(tech)
end

-- This is an explicit campaign action. Jobs and personalities never call it.
function Job.queue_research(name)
  if type(name) ~= "string" or name == "" then return nil, "tech must be a technology name" end
  local force = game.forces.player
  local tech = force.technologies[name]
  if not tech then return nil, "no such technology: " .. name end
  if tech.researched then return nil, name .. " is already researched" end
  if not tech.enabled then return nil, name .. " is disabled" end
  if tech.prototype.research_trigger then return nil, name .. " unlocks through a trigger, not lab research" end
  local missing = prerequisite_missing(tech)
  if missing then return nil, name .. " needs prerequisite " .. missing .. " researched first" end
  if force.current_research and force.current_research.name == name then
    return nil, name .. " is already being researched"
  end
  for _, queued in ipairs(force.research_queue or {}) do
    if (type(queued) == "string" and queued or queued.name) == name then
      return nil, name .. " is already queued"
    end
  end
  if not force.add_research(tech) then return nil, "the game refused to queue " .. name end
  local state = crew()
  state.research_queue_log = state.research_queue_log or {}
  local entry = {tech = name, tick = game.tick, action = "queued"}
  table.insert(state.research_queue_log, entry)
  if #state.research_queue_log > 64 then table.remove(state.research_queue_log, 1) end
  Voice.record("research_queue", "queued " .. name, entry)
  return entry
end

function Job.research_state()
  local force = game.forces.player
  local queued, researched, available = {}, {}, {}
  for _, tech in ipairs(force.research_queue or {}) do
    queued[#queued + 1] = type(tech) == "string" and tech or tech.name
  end
  for name, tech in pairs(force.technologies) do
    if tech.researched then
      researched[#researched + 1] = name
    elseif researchable(tech) then
      local ingredients = {}
      for _, ingredient in ipairs(tech.research_unit_ingredients) do
        ingredients[#ingredients + 1] = {name = ingredient.name, amount = ingredient.amount}
      end
      table.sort(ingredients, function(a, b) return a.name < b.name end)
      available[#available + 1] = {name = name, unit_count = tech.research_unit_count or false,
        unit_time = tech.research_unit_energy or false, ingredients = ingredients}
    end
  end
  table.sort(researched)
  table.sort(available, function(a, b) return a.name < b.name end)
  return {current = force.current_research and force.current_research.name or false,
    queue = queued, progress = force.research_progress or 0, researched = researched,
    researchable_now = available, queue_actions = crew().research_queue_log or {}}
end

-- The research the player already queued. Never added to, never reordered.
local function queued_head(force)
  if force.current_research then return force.current_research end
  local queue = force.research_queue
  local first = queue and queue[1]
  if type(first) == "string" then return force.technologies[first] end
  return first
end

local function still_queued(force, tech)
  if force.current_research and force.current_research.name == tech.name then return true end
  for _, entry in ipairs(force.research_queue or {}) do
    local name = type(entry) == "string" and entry or entry.name
    if name == tech.name then return true end
  end
  return false
end

-- Only labs that can actually run count: packs in an unpowered lab are not
-- stock, and carrying more there starves the one that works. Falls back to
-- every lab when none has power, so a first lab still gets its packs.
local function find_labs(body)
  local all = body.surface.find_entities_filtered{type = "lab", force = body.force}
  local powered = {}
  for _, lab in ipairs(all) do
    if lab.status ~= defines.entity_status.no_power then powered[#powered + 1] = lab end
  end
  return #powered > 0 and powered or all
end

local function lab_stock(labs, pack)
  local total = 0
  for _, lab in ipairs(labs) do
    if lab.valid then
      local inventory = lab.get_inventory(defines.inventory.lab_input)
      if inventory then total = total + inventory.get_item_count(pack) end
    end
  end
  return total
end

-- Packs still needed for what is left of the research, by pack name.
local function pack_totals(force, tech)
  local current = force.current_research
  local progress = (current and current.name == tech.name) and force.research_progress or 0
  local units = math.max(1, math.ceil((tech.research_unit_count or 1) * (1 - progress)))
  local packs = {}
  for _, ingredient in ipairs(tech.research_unit_ingredients) do
    packs[#packs + 1] = {name = ingredient.name, total = units * (ingredient.amount or 1)}
  end
  table.sort(packs, function(a, b) return a.name < b.name end)
  return packs, units
end

local function advance_research(job, body)
  local force = body.force
  local tech = force.technologies[job.tech]
  if not tech then return Job.abort("I lost track of the research " .. tostring(job.tech) .. ".") end
  if tech.researched then return finish(job, tech.name .. " is researched.") end
  if not still_queued(force, tech) then
    return Job.abort(tech.name .. " is no longer queued, so there is nothing for me to feed.")
  end
  local labs = find_labs(body)
  if #labs == 0 then return Job.abort("there is no lab to carry science to any more.") end
  if (job.rounds or 0) >= MAX_ROUNDS then
    return Job.abort("I have made trip after trip for " .. tech.name .. " and it is still not done.")
  end

  for _, pack in ipairs((pack_totals(force, tech))) do
    local short = pack.total - lab_stock(labs, pack.name)
    if short > 0 then
      local want = math.min(short, CHUNK)
      local have = Hands.carrying(body, pack.name)
      if have > 0 then
        -- Take what is in hand to the lab first, so crafting always starts from
        -- an empty slot and never has to count its own product as an ingredient.
        local amount = math.min(have, want)
        say(string.format("taking %d %s to the lab.", amount, pack.name))
        queue(job, "deliver", {item = pack.name, into = labs[1].name, count = amount, reach = 512})
        return
      end
      local kind, detail, missing = prepare(body, pack.name, want)
      if not kind then return Job.abort(detail .. ".") end
      if kind == "smelt" then
        if (job.smelts or 0) >= MAX_SMELTS * 4 then
          return Job.abort(string.format("I keep smelting %s and still do not have enough for %s.", detail.plate, pack.name))
        end
        job.smelts = (job.smelts or 0) + 1
        say(string.format("%s needs %d more %s -- smelting that first.", pack.name, missing, detail.plate))
        queue(job, "smelt", detail)
        return
      end
      if #detail.mine > 0 then
        say(string.format("collecting %s by hand for %d %s.", list_of(detail.mine), want, pack.name))
      else
        say(string.format("crafting %d %s from what I carry.", want, pack.name))
      end
      queue(job, "make", {item = pack.name, count = want, reach = 512})
      return
    end
  end
  finish(job, string.format("the lab has all the science it needs for %s.", tech.name))
end

function Job.research(player)
  local body = Body.get()
  if not body then return nil, "I do not have a body in the world yet." end
  local force = body.force
  local tech = queued_head(force)
  if not tech then
    return nil, "Nothing is queued for research. Queue a technology and ask again -- I will not touch your queue."
  end
  if #find_labs(body) == 0 then
    return nil, string.format("There is no lab to carry science to for %s. Build one and ask again.", tech.name)
  end
  -- Refuse up front if a pack cannot be had by hand, naming what is missing.
  for _, pack in ipairs((pack_totals(force, tech))) do
    local kind, detail = prepare(body, pack.name, 1)
    if not kind then
      return nil, string.format("%s needs %s: %s.", tech.name, pack.name, detail)
    end
  end

  local job = {kind = "research", tech = tech.name, player = player, rounds = 0}
  drop_current()
  crew().last_research = nil
  crew().job = job
  local _, units = pack_totals(force, tech)
  say(string.format("right -- %s is queued: %d units. I will make the science and carry it to the lab.", tech.name, units))
  advance_research(job, body)
  return true
end

-- ---------------------------------------------------------------------------
-- the clock
-- ---------------------------------------------------------------------------

function Job.tick()
  local state = crew()
  local job = state.job
  if not job then return end
  local body = Body.get()
  if not body then
    return Job.abort("I lost my body, so I gave up on " .. describe(job) .. ".")
  end

  local plan = state.plan
  local awaiting = job.awaiting
  if awaiting then
    if plan and plan.started >= awaiting.tick then
      if plan.name ~= awaiting.directive then
        -- Somebody started something else by hand; theirs wins and the job lets go.
        if job.kind == "research" then
          local tech = body.force.technologies[job.tech]
          state.last_research = {tech = job.tech, researched = tech and tech.researched or false,
            outcome = "interrupted", tick = game.tick}
        end
        state.job = nil
        say("someone gave me another directive, so I dropped " .. describe(job) .. ".")
        return
      end
      if plan.state == "running" then return end
      job.awaiting = nil
      if plan.state == "failed" then
        -- The plan has already said why in chat; add only what it means for the job.
        return Job.abort("I could not finish " .. describe(job) .. ".")
      elseif plan.state ~= "done" then
        if job.kind == "research" then
          local tech = body.force.technologies[job.tech]
          state.last_research = {tech = job.tech, researched = tech and tech.researched or false,
            outcome = "interrupted", tick = game.tick}
        end
        state.job = nil -- cancelled: stop already said so
        return
      end
    elseif game.tick - awaiting.tick > AWAIT_START then
      return Job.abort("the bridge never picked up my request -- is crewmate serve running?")
    else
      return
    end
  end

  if job.kind == "research" then
    advance_research(job, body)
  else
    advance_build(job, body)
  end
end

-- The bridge tells the job when it could not start the directive it asked for,
-- so the player hears why straight away instead of after a timeout.
function Job.blocked(message)
  if crew().job and crew().job.awaiting then
    Job.abort("I could not start that: " .. tostring(message) .. ".")
  end
end

return Job
