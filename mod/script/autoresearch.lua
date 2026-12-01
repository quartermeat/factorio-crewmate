-- Research autopilot: research must never wait on a human. When the force has
-- nothing being researched or queued, queue the cheapest technology that is on
-- the path to the goal and whose science packs can actually be made. Uses the
-- same validated queue action as the campaign (Job.queue_research).
local Job = require("script.job")
local Voice = require("script.voice")
local AutoResearch = {}

-- Stages, in order: the economy first (belts, drills, green science, steel,
-- power distribution), then the rocket and the Space Age victory chain.
-- Each stage is finished before the next unless it cannot progress yet.
local DEFAULT_GOALS = {"logistics", "electric-mining-drill", "logistic-science-pack", "steel-processing",
  "electric-energy-distribution-1", "automation-2", "advanced-material-processing", "engine",
  "advanced-circuit", "chemical-science-pack", "rocket-silo", "stellar-discovery-solar-system-edge"}
local CHECK_TICKS = 120

local function settings()
  storage.crew = storage.crew or {}
  storage.crew.autoresearch = storage.crew.autoresearch or {on = false, goals = DEFAULT_GOALS}
  return storage.crew.autoresearch
end

-- Every technology the goals need, including the goals themselves.
local function needed(force, goals)
  local set, stack = {}, {}
  for _, name in ipairs(goals) do
    if force.technologies[name] then stack[#stack + 1] = force.technologies[name] end
  end
  while #stack > 0 do
    local tech = table.remove(stack)
    if not set[tech.name] then
      set[tech.name] = true
      for _, pre in pairs(tech.prerequisites) do stack[#stack + 1] = pre end
    end
  end
  return set
end

local function prerequisites_done(tech)
  for _, pre in pairs(tech.prerequisites) do
    if not pre.researched then return false end
  end
  return true
end

-- Only techs whose every science pack has an enabled recipe can progress.
local function packs_makeable(force, tech)
  for _, ingredient in ipairs(tech.research_unit_ingredients) do
    local recipe = force.recipes[ingredient.name]
    if not (recipe and recipe.enabled) then return false end
  end
  return true
end

local function cost(tech)
  return (tech.research_unit_count or 0) * #tech.research_unit_ingredients * (tech.research_unit_energy or 60)
end

local function cheapest(force, want)
  local best, best_cost
  for name, tech in pairs(force.technologies) do
    if want[name] and not tech.researched and tech.enabled and not tech.prototype.research_trigger
        and prerequisites_done(tech) and packs_makeable(force, tech) then
      local c = cost(tech)
      if not best or c < best_cost or (c == best_cost and name < best.name) then
        best, best_cost = tech, c
      end
    end
  end
  return best
end

-- The next technology to research, or nil and a reason. Goals are worked in
-- order: the cheapest researchable step toward the first unfinished goal that
-- can progress now.
function AutoResearch.pick(force, goals)
  for _, goal in ipairs(goals or settings().goals) do
    local tech = force.technologies[goal]
    if tech and not tech.researched then
      local best = cheapest(force, needed(force, {goal}))
      if best then return best end
    end
  end
  return nil, "nothing on the goal path is lab-researchable with makeable packs"
end

local function idle(force)
  return not force.current_research and #(force.research_queue or {}) == 0
end

function AutoResearch.tick()
  local s = settings()
  if not s.on then return end
  local force = game.forces.player
  if not idle(force) then return end
  local tech, why = AutoResearch.pick(force, s.goals)
  if not tech then
    if s.last_reason ~= why then
      s.last_reason = why
      Voice.record("research_auto", why, {tick = game.tick})
    end
    return
  end
  local entry, err = Job.queue_research(tech.name)
  s.last_reason = entry and ("queued " .. tech.name) or err
  s.last_pick = {tech = tech.name, tick = game.tick, ok = entry ~= nil, error = err}
end

function AutoResearch.configure(argument)
  local s = settings()
  if argument.on ~= nil then s.on = argument.on and true or false end
  if type(argument.goals) == "table" and #argument.goals > 0 then
    local goals = {}
    for _, name in ipairs(argument.goals) do
      if type(name) ~= "string" or not game.forces.player.technologies[name] then
        return nil, "unknown goal technology: " .. tostring(name)
      end
      goals[#goals + 1] = name
    end
    s.goals = goals
  end
  return AutoResearch.status()
end

function AutoResearch.status()
  local s = settings()
  local force = game.forces.player
  local next_tech = AutoResearch.pick(force, s.goals)
  return {on = s.on, goals = s.goals, next = next_tech and next_tech.name or false,
    last = s.last_reason or false,
    current = force.current_research and force.current_research.name or false}
end

script.on_nth_tick(CHECK_TICKS, AutoResearch.tick)

return AutoResearch
