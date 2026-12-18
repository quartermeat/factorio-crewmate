-- Directives arrive here already compiled: a flat list of steps with absolute
-- positions. The mod's job is only to carry them out honestly -- walk there,
-- reach for it, admit when it cannot -- and to keep a record of what happened.

local Body = require("script.body")
local Hands = require("script.hands")
local Works = require("script.works")
local Craft = require("script.craft")
local Personality = require("script.personality")
local Conditions = require("script.conditions")
local Voice = require("script.voice")
local Job = require("script.job")
local Stash = require("script.stash")
local Salvage = require("script.salvage")
local Labrow = require("script.labrow")
local Coalfeed = require("script.coalfeed")
local Upkeep = require("script.upkeep")

local Plan = {}

local STEP_TIMEOUT = 60 * 60       -- a minute of no progress before a step gives up
local BUILD_TIMEOUT = 60 * 60 * 4  -- building a whole site is allowed to take longer
local TICK_RATE = 15
local MINE_STUCK_TICKS = 60 * 15
local MINE_UNREACHABLE_LIMIT = 3
local MINE_MOVED_TILES = 3

local function crew()
  storage.crew = storage.crew or {}
  return storage.crew
end

local function announce(message, kind, key)
  Body.say(message, kind or "progress", key)
end

-- Describe the work from structured parameters only. Never echo arbitrary
-- message or blueprint fields while summarising a directive.
local function describe(step)
  local verb = tostring(step["do"]):gsub("_", " ")
  local parts = {verb}
  local function add(value, prefix)
    if type(value) == "string" or type(value) == "number" then
      parts[#parts + 1] = (prefix or "") .. value
    end
  end
  add(step.count or step.amount)
  add(step.item or step.recipe or step.resource or step.entity)
  add(step.from, "from ")
  add(step.into or step.to, "to ")
  if type(step.x) == "number" and type(step.y) == "number" then
    add(string.format("(%.1f, %.1f)", step.x, step.y), "at ")
  else
    add(step.at, "at ")
  end
  if verb == "wait" then add(tostring(step.ticks or 60) .. " ticks") end
  return table.concat(parts, " ")
end

local function work_line(plan, step)
  return string.format("%s %d/%d · %s", plan.name, plan.index, #plan.steps, describe(step))
end

function Plan.joined(event)
  local player = game.get_player(event.player_index)
  if not player then return end
  Body.each(function()
    local plan = crew().plan
    if plan and plan.state == "running" and plan.steps[plan.index] then
      Voice.reply(player, Voice.line(work_line(plan, plan.steps[plan.index])))
    end
  end)
end

local function record(plan, outcome, detail)
  plan.log[#plan.log + 1] = {step = plan.index, outcome = outcome, detail = detail, tick = game.tick}
  if outcome == "took" or outcome == "inserted" or outcome == "repaired" or
      outcome == "looted" or outcome == "waiting" or outcome == "fuelled" then
    announce(outcome .. " " .. tostring(detail))
  end
  Voice.record("step", outcome, {plan = plan.name, step = plan.index, detail = detail})
end

-- A finished directive is a finished episode: forget its goal so running it
-- again announces itself instead of being mistaken for the same standing goal.
local function release(plan)
  Voice.forget("goal:" .. plan.name)
  Voice.forget("plan:" .. plan.name)
end

local function fail(plan, reason)
  Body.sign(nil)
  plan.state = "failed"
  plan.error = reason
  record(plan, "failed", reason)
  release(plan)
  Body.halt()
  announce(string.format("stopped at step %d of %d: %s", plan.index, #plan.steps, reason), "error", "plan:" .. plan.name)
end

local function finish(plan)
  plan.state = "done"
  release(plan)
  announce(string.format("%s: done.", plan.name), "milestone")
end

local function advance(plan)
  Voice.record("step_done", plan.name, {step = plan.index, action = plan.steps[plan.index] and plan.steps[plan.index]["do"]})
  plan.index = plan.index + 1
  plan.step_started = game.tick
  local watch = plan.fuel_watch
  local next_step = plan.steps[plan.index]
  if watch and game.tick >= watch.next_tick and
      (not next_step or next_step["do"] ~= "refuel_grid") then
    table.insert(plan.steps, plan.index, {["do"] = "refuel_grid", radius = watch.radius,
      minimum = watch.minimum, reach = watch.reach})
    watch.next_tick = game.tick + watch.interval
  end
  if plan.index > #plan.steps then finish(plan) end
end

-- Walk into range before reaching for something. Returns true when the body is
-- close enough to act this tick.
local function approach(body, position)
  if Hands.within_reach(body, position) then
    Body.halt()
    return true
  end
  Body.walk_to(position)
  return false
end

-- Marks are positions a directive works out as it goes -- where the coal turned
-- out to be, where the drill row ended up -- so later steps can refer to them by
-- name instead of carrying coordinates a file could not have known.
local function mark(plan, name, value)
  plan.marks = plan.marks or {}
  plan.marks[name] = value
end

local function marked(plan, name)
  return plan.marks and plan.marks[name]
end

local function site_of(plan, body, padding)
  local anchor = plan.anchor or body.position
  padding = padding or 64
  return {{anchor.x - padding, anchor.y - padding}, {anchor.x + padding, anchor.y + padding}}
end

-- Marked-out work refers to things that may not be built yet, so a ghost counts.
local function find_thing(plan, body, name, padding)
  local area = site_of(plan, body, padding or 96)
  local built = body.surface.find_entities_filtered{name = name, area = area, force = body.force, limit = 1}[1]
  if built then return built end
  for _, candidate in pairs(body.surface.find_entities_filtered{name = "entity-ghost", area = area, force = body.force}) do
    if candidate.ghost_name == name then return candidate end
  end
end

local HANDLERS = {}
local DIRECTION_NAMES = {[0] = "north", [4] = "east", [8] = "south", [12] = "west"}

-- Science construction is long enough to resume in stages. Checkpoints belong
-- to the world, not the transient plan, and are only set after a stage finishes.
HANDLERS.resume_stage = function(plan, body, step)
  local saved = crew().science_block_stages and crew().science_block_stages[step.stage]
  if saved then
    if type(saved) == "table" then
      plan.marks, plan.anchor, plan.site = saved.marks, saved.anchor, saved.site
    end
    for index = plan.index + 1, #plan.steps do
      if plan.steps[index]["do"] == "label" and plan.steps[index].name == step.to then
        record(plan, "resumed", step.stage)
        plan.index, plan.step_started = index + 1, game.tick
        return
      end
    end
    return fail(plan, "missing resume label " .. tostring(step.to))
  end
  advance(plan)
end

HANDLERS.checkpoint = function(plan, body, step)
  local state = crew()
  state.science_block_stages = state.science_block_stages or {}
  state.science_block_stages[step.stage] = step.save_marks and
    {marks = plan.marks, anchor = plan.anchor, site = plan.site} or true
  record(plan, "checkpoint", step.stage)
  advance(plan)
end

HANDLERS.coal_feed_scan = function(plan, body, step)
  local state, detail = Coalfeed.scan(body, plan, step)
  if not state then return fail(plan, detail) end
  record(plan, state, detail)
  if state == "planned" then announce("coal feed: " .. detail .. ".", "goal", "coal-feed") end
  advance(plan)
end

HANDLERS.coal_feed_verify = function(plan, body, step)
  local state, detail = Coalfeed.verify(body, plan, step)
  if state == "waiting" then return end
  if not state then return fail(plan, detail) end
  record(plan, "verified", detail)
  announce("coal feed: " .. detail .. ".", "milestone")
  advance(plan)
end

HANDLERS.lab_expand_prepare = function(plan, body, step)
  local site, err = Labrow.locate(body, step.radius)
  if not site then return fail(plan, err) end
  plan.lab_expand = site
  record(plan, "found", string.format("fed lab row of %d; next lab at %.1f,%.1f",
    site.length, site.lab.x, site.lab.y))
  announce(string.format("extending the powered row of %d labs at %.1f,%.1f.",
    site.length, site.lab.x, site.lab.y), "goal", "lab-expand")
  advance(plan)
end

HANDLERS.lab_expand_mark = function(plan, body, step)
  local site = plan.lab_expand
  if not site then return fail(plan, "lab row extension site was not found") end
  local marked, err = Labrow.mark(body, site)
  if not marked then return fail(plan, err) end
  plan.anchor = site.previous
  plan.site = {{site.lab.x - 8, site.lab.y - 8}, {site.lab.x + 8, site.lab.y + 8}}
  record(plan, "marked", "new lab and lab-to-lab feeder ghosts")
  advance(plan)
end

HANDLERS.lab_expand_verify = function(plan, body, step)
  local site = plan.lab_expand
  if not site then return fail(plan, "lab row extension site was not found") end
  local detail, err = Labrow.verify(body, site)
  if not detail then return fail(plan, err) end
  record(plan, "verified", detail)
  announce(detail .. ".", "milestone")
  advance(plan)
end

HANDLERS.salvage = function(plan, body, step)
  local outcome, detail = Salvage.tick(body, plan, step)
  if outcome == "working" then return end
  if outcome == "error" then return fail(plan, detail) end
  record(plan, outcome, detail)
  if outcome == "started" then
    announce("salvaging the crash site -- " .. detail .. ".", "goal", "salvage")
  elseif outcome == "done" then
    announce(detail .. ".", "milestone")
    advance(plan)
  end
end

HANDLERS.shared_chest_place = function(plan, body, step)
  local state, value = Stash.place(body, step)
  if state == "walking" then return end
  if state == "make" then
    table.insert(plan.steps, plan.index, {["do"] = "make", item = value, count = 1})
    plan.step_started = game.tick
    announce("making a " .. value .. " for our shared chest.", "goal", "shared-chest")
    return
  end
  if not state then return fail(plan, value) end
  record(plan, "placed", string.format("shared chest at %.1f,%.1f", value.position.x, value.position.y))
  announce("shared chest ready.", "milestone")
  advance(plan)
end

HANDLERS.stash = function(plan, body, step)
  local moved, err = Stash.deposit(body, step.keep)
  if err == "walking" then return end
  if not moved then return fail(plan, err) end
  local total = 0
  for _, entry in ipairs(moved) do total = total + entry.count end
  record(plan, "stashed", string.format("%d items", total))
  announce(string.format("stashed %d items in the shared chest.", total), "milestone")
  advance(plan)
end

HANDLERS.fetch = function(plan, body, step)
  local moved, err = Stash.fetch(body, step.item, step.count)
  if err == "walking" then return end
  if not moved then return fail(plan, err) end
  record(plan, "fetched", string.format("%d %s", moved, step.item))
  announce(string.format("fetched %d %s from the shared chest.", moved, step.item), "milestone")
  advance(plan)
end

-- Labels and jumps: enough control flow to loop "mine a bit, check, mine again"
-- without anything outside the game deciding anything.
HANDLERS.label = function(plan, body, step)
  advance(plan)
end

HANDLERS.jump = function(plan, body, step)
  local target = step.to
  for index, candidate in ipairs(plan.steps) do
    if candidate["do"] == "label" and candidate.name == target then
      plan.index = index
      plan.step_started = game.tick
      plan.jumps = (plan.jumps or 0) + 1
      if plan.jumps > (step.limit or 500) then
        return fail(plan, "this directive is going round in circles")
      end
      return
    end
  end
  fail(plan, "there is no label called " .. tostring(target))
end

HANDLERS.say = function(plan, body, step)
  announce(step.message or "")
  advance(plan)
end

HANDLERS.goto_position = function(plan, body, step)
  if type(step.at) == "string" then
    local place = marked(plan, step.at)
    if not place then return fail(plan, "I have not found " .. step.at .. " yet") end
    step.x, step.y = place.x, place.y
  end
  local target = {x = step.x, y = step.y}
  local dx, dy = body.position.x - target.x, body.position.y - target.y
  if math.sqrt(dx * dx + dy * dy) <= (step.within or 3) then
    Body.halt()
    advance(plan)
    return
  end
  Body.walk_to(target, step.within or 3)
end

-- Where the person who asked is standing: the one who gave the job if they are
-- here, otherwise whoever is nearest. "Put it near me" is the whole point of
-- being asked to build something.
local function player_position(body)
  local job = crew().job
  local named = job and job.player and game.get_player(job.player)
  if named and named.connected and named.character and named.surface == body.surface then
    return named.position
  end
  local nearest, gap
  for _, player in ipairs(game.connected_players) do
    if player.character and player.surface == body.surface then
      local dx, dy = player.position.x - body.position.x, player.position.y - body.position.y
      local away = dx * dx + dy * dy
      if not gap or away < gap then nearest, gap = player, away end
    end
  end
  return nearest and nearest.position or nil
end

HANDLERS.place = function(plan, body, step)
  -- A step that names no position means "put it down where you are standing",
  -- which is what makes a thing the body just built usable without the
  -- directive having to guess at coordinates on a map it has never seen.
  -- `near: player` puts it down beside whoever asked instead, and `count`
  -- repeats the step until that many are down.
  local where = step.at and marked(plan, step.at) or {x = step.x, y = step.y}
  local direction = step.direction or (step.at and where and DIRECTION_NAMES[where.direction])
  if step.at and not where then return fail(plan, "I have not marked " .. step.at) end
  if not (where.x and where.y) then
    local spot, err = plan.place_target
    if not spot then
      local around = step.near == "player" and player_position(body) or nil
      spot, err = Hands.free_spot(body, step.entity, Hands.direction(direction), around)
    end
    if not spot and step.optional then
      record(plan, "skipped", err)
      advance(plan)
      return
    end
    if not spot then
      -- Nowhere to put it *this tick* usually means the body is still walking
      -- through trees, not that there is nowhere at all. Every other handler
      -- leaves the step running and lets the step timeout decide it is
      -- genuinely impossible; failing on the first look threw away a directive
      -- that would have succeeded a second later.
      if not plan.place_waiting then
        plan.place_waiting = true
        record(plan, "waiting", err)
      end
      return
    end
    plan.place_waiting = nil
    -- Keep this destination while walking. Without a connected player,
    -- `near: player` searches around the moving body; choosing a new spot on
    -- every tick makes it chase a target that moves ahead of it.
    plan.place_target = spot
    where = spot
  end
  if not approach(body, where) then return end
  local built, err = Hands.place(body, {entity = step.entity, direction = direction,
    x = where.x, y = where.y})
  if not built then
    if step.optional then
      record(plan, "skipped", err)
      advance(plan)
      return
    end
    return fail(plan, err)
  end
  plan.placed = (plan.placed or 0) + 1
  plan.place_target = nil
  if step.as then mark(plan, step.as, built.position) end
  record(plan, "placed", step.entity)
  local wanted = tonumber(step.count) or 1
  if plan.placed < wanted and Hands.carrying(body, (Hands.item_for(step.entity))) > 0 then
    plan.step_started = game.tick -- one more down is progress, not a stall
    return
  end
  plan.placed = nil
  if wanted > 1 then
    announce(string.format("put down %d %s.", wanted, step.entity), "milestone")
  end
  advance(plan)
end

local function target_of(plan, body, step)
  if step.at then return marked(plan, step.at) end
  if not step.into then return {x = step.x, y = step.y} end
  local reach = tonumber(step.radius) or 32
  local site = plan.site or
  {
    {body.position.x - reach, body.position.y - reach},
    {body.position.x + reach, body.position.y + reach},
  }
  -- Feed the hungriest, not the closest: filling the near oven again while the
  -- far one stands empty is how a second furnace ends up decorative.
  local candidates = body.surface.find_entities_filtered{name = step.into, area = site, force = body.force}
  -- Coordinates given by the caller name one machine: fill that one or none.
  -- Choosing "the hungriest iron-chest" instead once poured 499 coal into the
  -- plastic chest feeding the circuit assemblers.
  if step.pinned then
    local there = body.surface.find_entities_filtered{
      name = step.into, position = {x = step.pinned.x, y = step.pinned.y}, radius = 1.5, force = body.force,
    }
    return there[1] and there[1].position or nil
  end
  -- A machine without power is not worth feeding while one with power waits.
  local working = {}
  for _, candidate in pairs(candidates) do
    if candidate.status ~= defines.entity_status.no_power then working[#working + 1] = candidate end
  end
  if #working > 0 then candidates = working end
  -- The hungriest oven is no use if it is busy with a different ore: a copper
  -- furnace holds no iron ore, so it looks hungriest and refuses every load.
  if step.item then
    local willing = {}
    for _, candidate in pairs(candidates) do
      if candidate.can_insert{name = step.item, count = 1} then willing[#willing + 1] = candidate end
    end
    if #willing > 0 then candidates = willing end
  end
  -- A lab needs every pack of the research at once: a red pack in a lab that
  -- holds only red waits forever, so labs holding the other packs come first.
  local function partners(candidate)
    if candidate.type ~= "lab" or not step.item then return 0 end
    local count = 0
    local inventory = candidate.get_inventory(defines.inventory.lab_input)
    if not inventory then return 0 end
    for _, stack in pairs(inventory.get_contents()) do
      if stack.name ~= step.item and stack.count > 0 then count = count + 1 end
    end
    return count
  end
  local best, best_held, best_gap, best_partners
  for _, candidate in pairs(candidates) do
    local held = step.item and candidate.get_item_count(step.item) or 0
    local paired = partners(candidate)
    local dx, dy = candidate.position.x - body.position.x, candidate.position.y - body.position.y
    local gap = dx * dx + dy * dy
    if not best or paired > best_partners or (paired == best_partners and
      (held < best_held or (held == best_held and gap < best_gap))) then
      best, best_held, best_gap, best_partners = candidate, held, gap, paired
    end
  end
  return best and best.position
end

-- Nearest machine of a given name, as an entity rather than a position: taking
-- from one means reaching into its inventory, not just standing near it.
-- Which of several identical machines to walk to. Nearest is the wrong answer
-- once there is more than one: it empties the near oven of its single plate
-- over and over while the far one sits full and starving. `score` ranks them by
-- what they hold, and distance only breaks ties.
local function entity_of(plan, body, name, score, at)
  local site = at and {{at.x - 2, at.y - 2}, {at.x + 2, at.y + 2}} or plan.site or
  {
    {body.position.x - 32, body.position.y - 32},
    {body.position.x + 32, body.position.y + 32},
  }
  local best, best_rank, best_gap
  for _, candidate in ipairs(body.surface.find_entities_filtered{name = name, area = site, force = body.force}) do
    local rank = score and score(candidate) or 0
    if rank ~= nil then
      local dx, dy = candidate.position.x - body.position.x, candidate.position.y - body.position.y
      local gap = dx * dx + dy * dy
      if not best or rank > best_rank or (rank == best_rank and gap < best_gap) then
        best, best_rank, best_gap = candidate, rank, gap
      end
    end
  end
  return best
end

-- Empty a machine's output into its pockets. Marked `optional` in a directive
-- this becomes "collect whatever is ready", which is what a smelting loop wants:
-- nothing ready yet is a reason to wait, not a reason to stop.
HANDLERS.take = function(plan, body, step)
  -- The nearest machine is not the one worth walking to: the nearest one with
  -- something in it is. With two furnaces running, always emptying the closer
  -- one leaves the other to fill its output slot and stall, and the body never
  -- goes back for it.
  -- Go where the plates are. The fullest output first, so a backlog is cleared
  -- rather than left behind for the convenience of a nearer machine holding one.
  local at = step.at and marked(plan, step.at)
  if step.at and not at then return fail(plan, "I have not marked " .. step.at) end
  local target = entity_of(plan, body, step.from, function(candidate)
    if step.at then
      local dx, dy = candidate.position.x - at.x, candidate.position.y - at.y
      if dx * dx + dy * dy > 2.25 then return nil end
    end
    local output = candidate.get_output_inventory()
    local held = 0
    if output then
      if step.item then
        held = output.get_item_count(step.item)
      else
        for _, stack in ipairs(output.get_contents()) do held = held + stack.count end
      end
    end
    if held == 0 then return nil end
    return held
  end, at)
  if not target then
    if step.optional then
      record(plan, "skipped", "nothing ready in any " .. tostring(step.from))
      advance(plan)
      return
    end
    target = entity_of(plan, body, step.from, nil, at)
  end
  if not target then return fail(plan, "there is no " .. tostring(step.from) .. " here to take from") end
  if step.wait_ticks then
    local output = target.get_output_inventory()
    local ready = output and (step.item and output.get_item_count(step.item) or #output.get_contents()) or 0
    if ready < (tonumber(step.minimum) or 1) and game.tick - plan.step_started < tonumber(step.wait_ticks) then return end
    if ready < (tonumber(step.minimum) or 1) then
      return fail(plan, tostring(step.from) .. " has only " .. ready .. " " .. tostring(step.item))
    end
  end
  if not approach(body, target.position) then return end
  local item = step.item
  if not item then
    -- A smelting run can follow a different metal. Collect the old output too,
    -- otherwise copper plates in the output slot prevent iron from coming out.
    local output = target.get_output_inventory()
    local contents = output and output.get_contents() or {}
    table.sort(contents, function(a, b) return a.name < b.name end)
    item = contents[1] and contents[1].name
  end
  local got, err, moved = Hands.take(body, {entity = target, item = item, count = step.count})
  if not got then
    if step.optional then
      record(plan, "skipped", err)
      advance(plan)
      return
    end
    return fail(plan, err)
  end
  record(plan, "took", string.format("%d %s", moved, item))
  advance(plan)
end

-- Pick up what a dead body dropped. A corpse belongs to no force and keeps its
-- pockets in a character_corpse inventory, so `take` (force-filtered, output
-- inventory) never finds it. Nearest corpse with anything in it, within
-- `radius` (default 64) of `x,y` or the body; everything that fits moves over.
HANDLERS.loot_corpse = function(plan, body, step)
  local centre = (step.x and step.y) and {x = tonumber(step.x), y = tonumber(step.y)} or body.position
  local best, gap
  for _, corpse in ipairs(body.surface.find_entities_filtered{
    name = "character-corpse", position = centre, radius = tonumber(step.radius) or 64,
  }) do
    local held = corpse.get_inventory(defines.inventory.character_corpse)
    if held and not held.is_empty() then
      local dx, dy = corpse.position.x - centre.x, corpse.position.y - centre.y
      if not best or dx * dx + dy * dy < gap then best, gap = corpse, dx * dx + dy * dy end
    end
  end
  if not best then
    if step.optional then record(plan, "skipped", "no corpse with anything in it"); advance(plan); return end
    return fail(plan, "there is no corpse with anything in it near here")
  end
  if not approach(body, best.position) then return end
  local source = best.get_inventory(defines.inventory.character_corpse)
  local pockets = body.get_main_inventory()
  local moved, left = 0, 0
  for i = 1, #source do
    local stack = source[i]
    if stack.valid_for_read then
      local put = pockets.insert(stack)
      if put > 0 then
        moved = moved + put
        if put >= stack.count then stack.clear() else stack.count = stack.count - put end
      end
      if stack.valid_for_read then left = left + stack.count end
    end
  end
  if moved == 0 then return fail(plan, "my pockets are full") end
  record(plan, "looted", string.format("%d items from a corpse at %.1f,%.1f (%d left)", moved, best.position.x, best.position.y, left))
  advance(plan)
end

-- Repair packs are spent from the body's pockets as health is restored. Keep
-- the chosen target across ticks so walking does not change the search centre.
HANDLERS.repair = function(plan, body, step)
  local state = plan.repair_state
  if not state then
    if (step.x == nil) ~= (step.y == nil) then
      return fail(plan, "repair needs both x and y")
    end
    local pinned = step.x ~= nil
    local centre = pinned and {x = tonumber(step.x), y = tonumber(step.y)} or
      {x = body.position.x, y = body.position.y}
    if not centre.x or not centre.y then return fail(plan, "invalid repair position") end
    state = {centre = centre, pinned = pinned, radius = pinned and 1.5 or
      math.min(256, math.max(0, tonumber(step.radius) or 32)),
      limit = math.max(1, math.floor(tonumber(step.limit) or 20)), done = 0}
    plan.repair_state = state
  end

  local function damaged(entity)
    return entity.valid and entity.name ~= "entity-ghost" and
      entity.max_health and entity.max_health > 0 and entity.health and
      entity.health < entity.max_health and (not step.name or entity.name == step.name)
  end
  local function candidates()
    local found = {}
    for _, entity in ipairs(body.surface.find_entities_filtered{
      position = state.centre, radius = state.radius, force = body.force,
    }) do
      if damaged(entity) then found[#found + 1] = entity end
    end
    table.sort(found, function(a, b)
      local af, bf = a.health / a.max_health, b.health / b.max_health
      if af ~= bf then return af < bf end
      local ap, bp = a.position, b.position
      local ad = (ap.x - state.centre.x)^2 + (ap.y - state.centre.y)^2
      local bd = (bp.x - state.centre.x)^2 + (bp.y - state.centre.y)^2
      if ad ~= bd then return ad < bd end
      return (a.unit_number or 0) < (b.unit_number or 0)
    end)
    return found
  end
  local function log_target(target)
    record(plan, "repaired", string.format("%s at %.1f,%.1f to %.0f%%",
      target.name, target.position.x, target.position.y,
      100 * target.health / target.max_health))
  end

  if state.target and not damaged(state.target) then
    if state.target.valid and state.healed and state.healed > 0 then
      log_target(state.target)
      state.done = state.done + 1
      plan.step_started = game.tick
    end
    state.target, state.healed, state.last_tick = nil, nil, nil
  end
  if state.done >= state.limit then plan.repair_state = nil; return advance(plan) end
  if not state.target then
    state.target = candidates()[1]
    if not state.target then
      if state.pinned and state.done == 0 then
        return fail(plan, string.format("no damaged entity at %.1f,%.1f", state.centre.x, state.centre.y))
      end
      plan.repair_state = nil
      return advance(plan)
    end
    state.healed = 0
    announce(string.format("repairing %s at %.1f,%.1f.", state.target.name,
      state.target.position.x, state.target.position.y), "progress")
  end

  local pockets = body.get_main_inventory()
  local pack
  if pockets then
    for i = 1, #pockets do
      local stack = pockets[i]
      if stack.valid_for_read and stack.name == "repair-pack" then pack = stack; break end
    end
  end
  if not pack then
    if state.healed > 0 and state.target.valid then log_target(state.target) end
    local remaining = #candidates()
    local reason = "no repair packs: set an assembler to repair-pack"
    if state.healed > 0 or state.done > 0 then
      reason = string.format("%s (%d damaged entities remain)", reason, remaining)
    end
    return fail(plan, reason)
  end
  if not approach(body, state.target.position) then
    state.last_tick = nil
    return
  end
  if not state.last_tick then state.last_tick = game.tick; return end
  local ticks = game.tick - state.last_tick
  state.last_tick = game.tick
  local speed = pack.prototype.speed or 0
  local amount = math.min(state.target.max_health - state.target.health,
    speed * ticks, pack.durability)
  if amount <= 0 then return fail(plan, "repair pack has no usable durability") end
  pack.drain_durability(amount)
  state.target.health = math.min(state.target.max_health, state.target.health + amount)
  state.healed = state.healed + amount
  plan.step_started = game.tick
end

-- A turret creep uses only turrets and magazines Crew carries. Keep the
-- placement and recovery state in the plan so each 15-tick pass does one action.
local function creep_targets(body, state)
  local targets = body.surface.find_entities_filtered{
    position = state.centre, radius = state.radius, force = "enemy",
    type = {"unit-spawner", "turret"},
  }
  local spawners, worms = 0, 0
  for _, target in ipairs(targets) do
    if target.type == "unit-spawner" then spawners = spawners + 1
    else worms = worms + 1 end
  end
  return targets, spawners, worms
end

-- Mine back placed turrets like a player would: in reach, after the mining
-- time. A failed creep leaves any turret still inside worm or spawner range
-- rather than walking the body into the nest to fetch it.
local function creep_recover(plan, body, state)
  for _, turret in ipairs(state.placed) do
    if turret.valid and not state.abandoned[turret.unit_number] then
      if state.outcome == "failed" and body.surface.count_entities_filtered{
          position = turret.position, radius = 26, force = "enemy",
          type = {"unit-spawner", "turret"}} > 0 then
        state.abandoned[turret.unit_number] = true
        state.left = state.left + 1
      elseif not body.can_reach_entity(turret) then
        state.mine_tick = nil
        Body.walk_to(turret.position, 1.5)
        return false
      else
        Body.halt()
        if not state.mine_tick then state.mine_tick = game.tick; return false end
        if game.tick - state.mine_tick < Hands.mining_ticks(turret) then return false end
        state.mine_tick = nil
        if not body.mine_entity(turret) then return nil, "my pockets cannot take the gun-turret" end
        state.recovered = state.recovered + 1
        plan.step_started = game.tick
        return false
      end
    end
  end
  Body.halt()
  return true
end

local function hurt(body, fraction)
  local most = body.max_health or 250
  return body.health < most * fraction
end

-- Candidate turret spots fan out around the approach line; a blocked or
-- rejected spot is remembered so the next pass tries a neighbour instead.
local function creep_spot(body, state, index, base)
  local column, row = index % 6, math.floor(index / 6)
  local centre_angle = (column - 2.5) * 0.18 + row * 0.08
  local range, lo, hi = 15.5 + row * 2, 11, 18.5
  if base then centre_angle, range, lo, hi = (index - (state.base_count - 1) / 2) * 0.22, 32, 28, 36 end
  for _, offset in ipairs{0, 0.15, -0.15, 0.3, -0.3, 0.45, -0.45} do
    for _, dr in ipairs{0, 1.5, -1.5} do
      local angle = centre_angle + offset
      local outward = state.ux * math.cos(angle) - state.uy * math.sin(angle)
      local sideways = state.uy * math.cos(angle) + state.ux * math.sin(angle)
      local guess = {x = state.nest.x + outward * (range + dr), y = state.nest.y + sideways * (range + dr)}
      local spot = body.surface.find_non_colliding_position("gun-turret", guess, 2, 0.5)
      if spot then
        local key = string.format("%.1f,%.1f", spot.x, spot.y)
        local d2 = (spot.x - state.nest.x)^2 + (spot.y - state.nest.y)^2
        if not state.bad[key] and d2 >= lo * lo and d2 <= hi * hi then return spot, key end
      end
    end
  end
end

-- Stand at the fire base until the body heals and no biters are near it.
local function creep_hold(body, state)
  local dx, dy = body.position.x - state.retreat.x, body.position.y - state.retreat.y
  if dx * dx + dy * dy > 2.25 then Body.walk_to(state.retreat, 1.5); state.hold_started = nil; return false end
  Body.halt()
  state.hold_started = state.hold_started or game.tick
  local near = body.surface.count_entities_filtered{position = state.retreat, radius = 22,
    force = "enemy", type = "unit"}
  return (near == 0 and not hurt(body, 0.9)) or game.tick - state.hold_started > 60 * 60
end

HANDLERS.creep = function(plan, body, step)
  local state = plan.creep_state
  if not state then
    local x, y = tonumber(step.x), tonumber(step.y)
    if not x or not y then return fail(plan, "creep needs x and y") end
    local radius = math.min(64, math.max(1, tonumber(step.radius) or 24))
    local wanted = math.min(12, math.max(1, math.floor(tonumber(step.turrets) or 4)))
    local per = math.max(1, math.floor(tonumber(step.per_turret) or 10))
    local timeout = math.min(900, math.max(1, tonumber(step.timeout) or 180)) * 60
    local ammo = step.ammo
    if not ammo then
      ammo = Hands.carrying(body, "piercing-rounds-magazine") > 0 and
        "piercing-rounds-magazine" or "firearm-magazine"
    end
    if ammo ~= "piercing-rounds-magazine" and ammo ~= "firearm-magazine" then
      return fail(plan, "creep needs firearm-magazine or piercing-rounds-magazine")
    end
    local turrets = Hands.carrying(body, "gun-turret")
    local magazines = Hands.carrying(body, ammo)
    if turrets < wanted then
      return fail(plan, string.format("need %d gun-turrets; only %d in my pockets", wanted, turrets))
    end
    if magazines < wanted * per then
      return fail(plan, string.format("need %d %s; only %d in my pockets",
        wanted * per, ammo, magazines))
    end
    -- A third of the turrets (one to three) form a fire base 32 tiles out,
    -- beyond small and medium worm reach; the body falls back behind it.
    local base_count = tonumber(step.base) or (wanted >= 3 and math.max(1, math.min(3, math.floor(wanted / 3))) or 0)
    base_count = math.max(0, math.min(wanted - 1, math.floor(base_count)))
    state = {centre = {x = x, y = y}, radius = radius, wanted = wanted,
      per = per, timeout = timeout, ammo = ammo, placed = {}, recovered = 0,
      phase = "place", next_check = game.tick, base_count = base_count,
      bad = {}, tries = 0, regroups = 0, abandoned = {}, left = 0}
    plan.creep_state = state
    local targets, spawners, worms = creep_targets(body, state)
    state.initial_spawners, state.initial_worms, state.last_spawners = spawners, worms, spawners
    if #targets == 0 then state.phase = "recover"; state.outcome = "cleared"; return end
    table.sort(targets, function(a, b)
      if (a.type == "unit-spawner") ~= (b.type == "unit-spawner") then
        return a.type == "unit-spawner"
      end
      local ap, bp = a.position, b.position
      local ad = (ap.x - body.position.x)^2 + (ap.y - body.position.y)^2
      local bd = (bp.x - body.position.x)^2 + (bp.y - body.position.y)^2
      if ad ~= bd then return ad < bd end
      return (a.unit_number or 0) < (b.unit_number or 0)
    end)
    local nest = targets[1].position
    local dx, dy = body.position.x - nest.x, body.position.y - nest.y
    local length = math.sqrt(dx * dx + dy * dy)
    if length < 0.1 then return fail(plan, "too close to choose a turret approach") end
    local ux, uy = dx / length, dy / length
    state.nest = {x = nest.x, y = nest.y}
    state.ux, state.uy = ux, uy
    state.retreat = {x = nest.x + ux * 35, y = nest.y + uy * 35}
    announce(string.format("creeping toward %d spawners and %d worms at %.1f,%.1f (fire base of %d first).",
      spawners, worms, x, y, base_count), "goal", "creep")
  end

  local forward = #state.placed - state.base_count

  if state.phase == "place" then
    if #state.placed >= state.wanted then
      state.phase = "retreat"
      record(plan, "placed", string.format("%d loaded gun-turrets", #state.placed))
      announce(string.format("placed %d loaded gun-turrets; falling back.", #state.placed), "progress")
      plan.step_started = game.tick
      return
    end
    -- Hurt while placing: fall back behind the fire base and heal, then resume.
    if hurt(body, 0.6) then
      state.regroups = state.regroups + 1
      state.spot = nil
      if state.regroups > 3 then
        if forward > 0 then state.phase = "retreat"; return end
        state.phase, state.outcome, state.reason = "recover", "failed", "kept getting hurt placing turrets"
        return
      end
      state.phase = "regroup"
      announce("taking damage; falling back to the fire base.", "progress")
      return
    end
    local base = #state.placed < state.base_count
    if not state.spot then
      local spot, key = creep_spot(body, state, base and #state.placed or forward, base)
      if not spot then
        if forward > 0 then state.phase = "retreat"; return end
        state.phase, state.outcome = "recover", "failed"
        state.reason = "no clear gun-turret position within range of the nest"
        return
      end
      state.spot, state.spot_key = spot, key
    end
    if not approach(body, state.spot) then return end
    local turret, err = Hands.place(body, {entity = "gun-turret", x = state.spot.x, y = state.spot.y})
    if not turret then
      state.bad[state.spot_key] = true
      state.spot, state.tries = nil, state.tries + 1
      if state.tries > 12 then
        if forward > 0 then state.phase = "retreat"; return end
        state.phase, state.outcome, state.reason = "recover", "failed", err
      end
      return
    end
    state.placed[#state.placed + 1] = turret
    state.spot = nil
    local loaded, load_err, moved = Hands.insert(body, {into = "gun-turret",
      x = turret.position.x, y = turret.position.y, item = state.ammo, count = state.per})
    if not loaded or moved < state.per then
      state.phase, state.outcome = "recover", "failed"
      state.reason = load_err or "turret accepted fewer magazines than requested"
      return
    end
    if #state.placed == state.base_count then
      state.phase = "settle"
      announce(string.format("fire base of %d turrets ready; advancing.", state.base_count), "progress")
    end
    plan.step_started = game.tick
    return
  end

  if state.phase == "settle" or state.phase == "regroup" then
    if not creep_hold(body, state) then return end
    state.hold_started, state.phase = nil, "place"
    plan.step_started = game.tick
    return
  end

  if state.phase == "retreat" then
    local dx, dy = body.position.x - state.retreat.x, body.position.y - state.retreat.y
    if dx * dx + dy * dy > 2.25 then Body.walk_to(state.retreat, 1.5); return end
    Body.halt()
    state.phase, state.wait_started, state.next_check = "wait", state.wait_started or game.tick, game.tick
    plan.step_started = game.tick
    return
  end

  if state.phase == "topup" then
    local turret = state.topup
    if turret.valid and Hands.carrying(body, state.ammo) > 0 and not hurt(body, 0.6) then
      if not approach(body, turret.position) then return end
      Hands.insert(body, {into = "gun-turret", x = turret.position.x,
        y = turret.position.y, item = state.ammo,
        count = math.min(state.per, Hands.carrying(body, state.ammo))})
    end
    state.topup, state.phase = nil, "retreat"
    return
  end

  if state.phase == "wait" then
    if game.tick < state.next_check then return end
    state.next_check = game.tick + 60
    local targets, spawners, worms = creep_targets(body, state)
    if spawners < state.last_spawners then
      for remaining = state.last_spawners - 1, spawners, -1 do
        record(plan, "nest down", string.format("%d spawners remain", remaining))
        announce(string.format("nest down; %d spawners remain.", remaining), "progress")
      end
      state.last_spawners = spawners
    end
    if #targets == 0 then state.phase, state.outcome = "recover", "cleared"; return end
    local live = 0
    for index, turret in ipairs(state.placed) do
      if turret.valid and index > state.base_count then
        live = live + 1
        local held = turret.get_inventory(defines.inventory.turret_ammo)
        -- Only walk forward to reload when the body is healthy.
        if held and held.get_item_count(state.ammo) < 3 and Hands.carrying(body, state.ammo) > 0
            and not hurt(body, 0.9) then
          state.topup = state.topup or turret
        end
      end
    end
    if live == 0 or game.tick - state.wait_started >= state.timeout then
      state.phase, state.outcome = "recover", "failed"
      state.reason = string.format("creep stopped with %d spawners and %d worms remaining (%d forward turrets survived)",
        spawners, worms, live)
    elseif state.topup then
      state.phase = "topup"
    end
    return
  end

  if state.phase == "recover" then
    local done, err = creep_recover(plan, body, state)
    if done == false then return end
    if done == nil then return fail(plan, "could not recover gun-turrets: " .. err) end
    plan.creep_state = nil
    if state.outcome == "failed" then
      local left = state.left > 0 and string.format("; left %d turrets in nest range", state.left) or ""
      return fail(plan, state.reason .. left)
    end
    record(plan, "cleared", string.format("%d spawners, %d worms at %.1f,%.1f; %d turrets recovered",
      state.initial_spawners, state.initial_worms, state.centre.x, state.centre.y, state.recovered))
    advance(plan)
  end
end

HANDLERS.insert = function(plan, body, step)
  -- Remember whether the caller gave coordinates before this handler writes its
  -- own choice into step.x/step.y (a looping directive revisits the same step).
  if step.pinned == nil then
    step.pinned = (step.into and step.x and step.y) and {x = tonumber(step.x), y = tonumber(step.y)} or false
  end
  local position = target_of(plan, body, step)
  if not position then
    -- Walking to a far ore patch puts the furnace outside the search box, and
    -- an optional step must skip that rather than take the directive down.
    if step.optional then
      record(plan, "skipped", "no " .. tostring(step.into) .. " within reach of here")
      advance(plan)
      return
    end
    if step.pinned then
      return fail(plan, string.format("there is no %s at %.1f,%.1f to fill", tostring(step.into), step.pinned.x, step.pinned.y))
    end
    return fail(plan, "there is no " .. tostring(step.into) .. " here to fill")
  end
  step.x, step.y = position.x, position.y
  if not approach(body, position) then return end
  local target, err, moved = Hands.insert(body, step)
  if not target then
    if step.optional then
      record(plan, "skipped", err)
      advance(plan)
      return
    end
    return fail(plan, err)
  end
  record(plan, "inserted", string.format("%d %s", moved, step.item))
  advance(plan)
end

-- Fill only the named machines in this layout. The items still come from
-- Crew's pockets, and each insertion still requires walking into build reach.
HANDLERS.fuel_all = function(plan, body, step)
  local targets = step.targets or {}
  local index = plan.fuel_index or 1
  local target = targets[index]
  if not target then
    plan.fuel_index = nil
    advance(plan)
    return
  end
  local spot = marked(plan, target.at)
  if not spot then return fail(plan, "I have not marked " .. tostring(target.at)) end
  if not approach(body, spot) then return end
  local machine = body.surface.find_entities_filtered{
    name = target.name, position = spot, radius = 0.5, force = body.force,
  }[1]
  if not machine then return fail(plan, target.name .. " was not built at " .. target.at) end
  local fuel = machine.get_fuel_inventory()
  if step.minimum and fuel and fuel.get_item_count(step.item or "coal") >= step.minimum then
    record(plan, "fuelled", target.at .. " has enough fuel")
    plan.fuel_index = index + 1
    plan.step_started = game.tick
    return
  end
  if step.auto_mine and Hands.carrying(body, step.item or "coal") < 20 then
    table.insert(plan.steps, plan.index, { ["do"] = "mine", resource = step.item or "coal",
      amount = step.auto_mine, radius = 512 })
    plan.step_started = game.tick
    return
  end
  local filled, err, moved = Hands.insert(body, {
    x = spot.x, y = spot.y, into = target.name, item = step.item or "coal", count = step.count or 100,
  })
  if not filled then return fail(plan, err) end
  record(plan, "fuelled", string.format("%s with %d coal", target.at, moved))
  plan.fuel_index = index + 1
  plan.step_started = game.tick
end

-- A directive can request periodic boiler tending while its other steps run.
-- Checks happen at step boundaries, preserving each handler's in-flight state.
HANDLERS.fuel_watch = function(plan, body, step)
  plan.fuel_watch = {interval = tonumber(step.interval) or 3600,
    next_tick = game.tick, radius = tonumber(step.radius) or 1024,
    minimum = tonumber(step.minimum) or 20, reach = tonumber(step.reach) or 512}
  record(plan, "watching", "steam boiler fuel")
  advance(plan)
end

HANDLERS.refuel_grid = function(plan, body, step)
  if not plan.grid_boilers then
    local boilers = body.surface.find_entities_filtered{
      name = "boiler", position = body.position, radius = step.radius or 1024, force = body.force,
    }
    table.sort(boilers, function(a, b) return a.unit_number < b.unit_number end)
    if #boilers == 0 then return fail(plan, "no steam boilers found to keep fueled") end
    plan.grid_boilers, plan.grid_index = boilers, 1
  end
  local boiler = plan.grid_boilers[plan.grid_index]
  if not boiler then
    plan.grid_boilers, plan.grid_index = nil, nil
    if plan.fuel_watch then plan.fuel_watch.next_tick = game.tick + plan.fuel_watch.interval end
    advance(plan)
    return
  end
  if not boiler.valid then return fail(plan, "a watched boiler disappeared") end
  local fuel = boiler.get_fuel_inventory()
  if fuel and fuel.get_item_count("coal") >= (step.minimum or 20) then
    plan.grid_index = plan.grid_index + 1
    plan.step_started = game.tick
    return
  end
  if not approach(body, boiler.position) then return end
  if Hands.carrying(body, "coal") < 20 then
    table.insert(plan.steps, plan.index, {["do"] = "mine", resource = "coal",
      amount = 100, radius = step.reach or 512})
    plan.step_started = game.tick
    return
  end
  local filled, err, moved = Hands.insert(body, {x = boiler.position.x, y = boiler.position.y,
    into = "boiler", item = "coal", count = 50})
  if not filled then return fail(plan, err) end
  record(plan, "fuelled", string.format("boiler with %d coal", moved))
  plan.grid_index = plan.grid_index + 1
  plan.step_started = game.tick
end

HANDLERS.set_recipe = function(plan, body, step)
  local spot = marked(plan, step.at)
  if not spot then return fail(plan, "I have not marked " .. tostring(step.at)) end
  if not approach(body, spot) then return end
  local machines = body.surface.find_entities_filtered{
    name = step.entity or "assembling-machine-1", position = spot, radius = 1.5, force = body.force,
  }
  -- A mark can sit half a tile off the built machine's centre once the stamp is
  -- aligned to a different-sized entity; take the nearest machine to the mark.
  local machine, gap
  for _, candidate in pairs(machines) do
    local d = (candidate.position.x - spot.x) ^ 2 + (candidate.position.y - spot.y) ^ 2
    if not gap or d < gap then machine, gap = candidate, d end
  end
  -- A player can edit or replace the assembler while Carl walks over.
  if step.protect_player and (not machine or machine.unit_number ~= step.unit_number or machine.last_user) then
    return fail(plan, "assembler changed or belongs to a player")
  end
  local set, err = Hands.set_recipe(body, machine, step.recipe)
  if not set then return fail(plan, err) end
  record(plan, "recipe", step.recipe)
  advance(plan)
end

HANDLERS.connect = function(plan, body, step)
  if not approach(body, {x = step.from_x, y = step.from_y}) then return end
  local connected, err = Hands.connect(body, step)
  if not connected then
    if step.optional then
      record(plan, "skipped", err)
      advance(plan)
      return
    end
    return fail(plan, err)
  end
  record(plan, "connected", "poles")
  advance(plan)
end

-- Two steps make a blueprint real: stamp it as ghosts, then walk the site
-- building them until none are left.
-- Stamping is a map-view action: a player marks out a blueprint from anywhere,
-- and only building it needs boots on the ground.
HANDLERS.stamp = function(plan, body, step)
  -- "at" may name a mark that an earlier step worked out.
  if type(step.at) == "string" then
    local site = marked(plan, step.at)
    if not site then return fail(plan, "I have not found " .. step.at .. " yet") end
    step.x, step.y = site.x, site.y
    step.direction = DIRECTION_NAMES[site.direction] or step.direction
  end
  local stamped, err
  if plan.name == "science-block" and (step.at == "block_site" or step.at == "block_power_site") then
    stamped, err = Works.stamp_resuming(body, step.blueprint, step.align or step.entity,
      {x = step.x, y = step.y}, step.direction)
  else
    stamped, err = Hands.stamp_aligned(body, step)
  end
  if not stamped then return fail(plan, err) end
  plan.anchor = {x = step.x, y = step.y}
  plan.site =
  {
    {step.x - (step.radius or 32), step.y - (step.radius or 32)},
    {step.x + (step.radius or 32), step.y + (step.radius or 32)},
  }
  record(plan, "stamped", string.format("%d ghosts", stamped.ghosts))
  local counts = {}
  for _, entry in ipairs(stamped.layout or {}) do
    counts[entry.name] = (counts[entry.name] or 0) + 1
    mark(plan, entry.name .. "_" .. counts[entry.name], entry.position)
  end
  advance(plan)
end

-- Build the site one ghost at a time, nearest first. A ghost the body cannot get
-- to within a reasonable time is set aside rather than allowed to wedge the
-- whole directive: the step finishes with what got built and says what did not,
-- which is what an unattended loop should do.
local REACH_ATTEMPT = 60 * 20

HANDLERS.build_ghosts = function(plan, body, step)
  local site = step.search and site_of(plan, body, step.search) or plan.site or site_of(plan, body, 128)
  plan.unreachable = plan.unreachable or {}

  local built, reason, position, key = Hands.build_nearest_ghost(body, site, plan.unreachable, plan.anchor)
  if built == false then
    Body.halt()
    plan.reaching = nil
    local left = 0
    for _ in pairs(plan.unreachable) do left = left + 1 end
    if reason == "unreachable" and left > 0 then
      record(plan, "gave up", string.format("%d pieces I could not get to or place", left))
      announce(string.format("built what I could; %d pieces I could not get to or place.", left), "error", "plan:" .. plan.name)
    else
      record(plan, "built", "site clear")
    end
    advance(plan)
    return
  end

  if not built then
    if reason == "walking" or reason == "standing" then
      local where = string.format("%.1f,%.1f", position.x, position.y)
      if reason == "walking" then
        if plan.reaching and plan.reaching.key == where then
          if game.tick - plan.reaching.since > REACH_ATTEMPT then
            plan.unreachable[where] = true
            plan.reaching = nil
            record(plan, "skipped", "could not reach " .. where)
            -- Setting one aside is progress: it is the step moving on, not
            -- the step stalling.
            plan.step_started = game.tick
            return
          end
        else
          plan.reaching = {key = where, since = game.tick}
        end
      end
      Body.walk_to(position)
      return
    end
    -- Something took the spot since it was marked out: set that one aside and
    -- carry on rather than abandoning the job.
    if key then
      plan.unreachable[key] = true
      record(plan, "skipped", reason)
      plan.step_started = game.tick
      return
    end
    return fail(plan, reason)
  end

  plan.reaching = nil
  plan.step_started = game.tick -- progress; do not time out mid-site
  record(plan, "built", built)
end

HANDLERS.find_resource = function(plan, body, step)
  local origin = step.near and marked(plan, step.near) or nil
  if step.near and not origin then return fail(plan, "I have not found " .. step.near .. " yet") end
  local found, err = Works.find_resource(body, step.resource, step.radius, step.kind, origin)
  if not found then
    local attempts = tonumber(step.attempts) or 0
    if step.explore and attempts < (tonumber(step.max_explore) or 12) then
      local leg = {["do"] = "explore", distance = step.explore, resource = step.resource}
      if step.explore_pattern == "rings" then
        -- Keep the search centred on the first failed lookup. Equal compass
        -- legs from the current position otherwise return to the same ground.
        step.search_origin = step.search_origin or {x = body.position.x, y = body.position.y}
        local angle = (attempts % 8) * math.pi / 4
        local radius = step.explore * (math.floor(attempts / 8) + 1)
        leg.distance = radius
        leg.target = {
          x = step.search_origin.x + math.cos(angle) * radius,
          y = step.search_origin.y + math.sin(angle) * radius,
        }
      end
      step.attempts = attempts + 1
      table.insert(plan.steps, plan.index, leg)
      record(plan, "searching", string.format("%s: exploring leg %d", step.resource, step.attempts))
      plan.step_started = game.tick
      return
    end
    return fail(plan, err)
  end
  -- Two marks: the near edge, which is where to walk, and the centre, which is
  -- where a row of drills wants to sit.
  mark(plan, step.as or step.resource, found.position)
  mark(plan, (step.as or step.resource) .. "_centre", found.centre)
  record(plan, "found", string.format("%s %.0f tiles away", step.resource, found.distance))
  if found.distance < 2 then
    announce(string.format("standing on the %s already -- %d tiles of it.", step.resource, found.tiles),
      "goal", "find:" .. step.resource)
  else
    announce(string.format("nearest %s is %.0f tiles away, %d tiles of it.", step.resource, found.distance, found.tiles),
      "goal", "find:" .. step.resource)
  end
  advance(plan)
end

-- Locate an existing machine for a later layout or connection. This keeps a
-- follow-on directive independent of marks from the directive that built it.
HANDLERS.find_machine = function(plan, body, step)
  local radius = tonumber(step.radius) or 512
  local best, gap
  for _, candidate in ipairs(body.surface.find_entities_filtered{
    name = step.entity, position = body.position, radius = radius, force = body.force,
  }) do
    local recipe = step.recipe and candidate.get_recipe() or nil
    if (not step.unit_number or candidate.unit_number == step.unit_number)
        and (not step.recipe or (recipe and recipe.name == step.recipe)) then
      local dx, dy = candidate.position.x - body.position.x, candidate.position.y - body.position.y
      local distance = dx * dx + dy * dy
      if step.select == "eastmost" then
        if not best or candidate.position.x > best.position.x then best, gap = candidate, distance end
      elseif not gap or distance < gap then best, gap = candidate, distance end
    end
  end
  if not best then return fail(plan, "no " .. tostring(step.entity) .. " within " .. radius .. " tiles") end
  mark(plan, step.as or step.entity, best.position)
  record(plan, "found", step.entity .. " at " .. string.format("%.1f,%.1f", best.position.x, best.position.y))
  advance(plan)
end

-- Taking items off a live belt is a normal player action. This lets a new line
-- draw plates from the existing science block without reading a player's chest
-- or creating items. It waits for the belt to carry the requested item.
HANDLERS.pickup_belt = function(plan, body, step)
  local wanted = tonumber(step.count) or 1
  local held = Hands.carrying(body, step.item)
  if held >= wanted then
    record(plan, "picked up", string.format("%d %s", held, step.item))
    advance(plan)
    return
  end
  local centre = step.near and marked(plan, step.near) or body.position
  if not centre then return fail(plan, "I have not marked " .. tostring(step.near)) end
  local best, best_gap, best_line
  for _, belt in ipairs(body.surface.find_entities_filtered{
    type = "transport-belt", position = centre, radius = tonumber(step.radius) or 96, force = body.force,
  }) do
    for index = 1, 2 do
      local line = belt.get_transport_line(index)
      if line and line.get_item_count(step.item) > 0 then
        local dx, dy = belt.position.x - body.position.x, belt.position.y - body.position.y
        local gap = dx * dx + dy * dy
        if not best_gap or gap < best_gap then best, best_gap, best_line = belt, gap, line end
      end
    end
  end
  if not best then
    if game.tick - plan.step_started > (tonumber(step.ticks) or 3000) then
      return fail(plan, "no " .. step.item .. " arrived on a belt near " .. tostring(step.near))
    end
    return
  end
  if not approach(body, best.position) then return end
  local inventory = body.get_main_inventory()
  local space = inventory.get_insertable_count(step.item)
  if space == 0 then return fail(plan, "my pockets are full while taking " .. step.item .. " from the belt") end
  local moved = best_line.remove_item{name = step.item, count = math.min(wanted - held,
    best_line.get_item_count(step.item), space)}
  if moved > 0 then
    inventory.insert{name = step.item, count = moved}
    plan.step_started = game.tick
  end
end

HANDLERS.check_products = function(plan, body, step)
  local spot = marked(plan, step.at)
  if not spot then return fail(plan, "I have not marked " .. tostring(step.at)) end
  local best, gap
  for _, candidate in ipairs(body.surface.find_entities_filtered{
    name = step.entity, position = spot, radius = 1.5, force = body.force,
  }) do
    local dx, dy = candidate.position.x - spot.x, candidate.position.y - spot.y
    local distance = dx * dx + dy * dy
    if not gap or distance < gap then best, gap = candidate, distance end
  end
  if not best then return fail(plan, tostring(step.entity) .. " was not built at " .. step.at) end
  if best.products_finished >= (tonumber(step.minimum) or 1) then
    record(plan, "verified", string.format("%s finished %d crafts", step.entity, best.products_finished))
    advance(plan)
    return
  end
  if game.tick - plan.step_started >= (tonumber(step.ticks) or 3000) then
    return fail(plan, tostring(step.entity) .. " at " .. step.at .. " produced nothing")
  end
end

HANDLERS.fluid_link = function(plan, body, step)
  local function machine(at, name)
    local spot = marked(plan, at)
    if not spot then return nil, "I have not marked " .. tostring(at) end
    local best, gap
    for _, candidate in ipairs(body.surface.find_entities_filtered{
      name = name, position = spot, radius = 1.5, force = body.force,
    }) do
      local dx, dy = candidate.position.x - spot.x, candidate.position.y - spot.y
      local distance = dx * dx + dy * dy
      if not gap or distance < gap then best, gap = candidate, distance end
    end
    if not best then return nil, name .. " was not built at " .. at end
    return best
  end
  local source, err = machine(step.from, step.source)
  if not source then return fail(plan, err) end
  local target, target_err = machine(step.to, step.target)
  if not target then return fail(plan, target_err) end
  local routed, route_err = Works.fluid_link(body, source, tonumber(step.source_index) or 1,
    target, tonumber(step.target_index) or 1, step.limit)
  if not routed then return fail(plan, route_err) end
  if routed.pipes > 0 then
    table.insert(plan.steps, plan.index + 1, {["do"] = "make", item = "pipe", count = routed.pipes, radius = step.radius or 512})
    table.insert(plan.steps, plan.index + 2, {["do"] = "build_ghosts", search = step.search or 512})
  end
  record(plan, "marked out", string.format("%d pipes over %d tiles", routed.pipes, routed.length))
  advance(plan)
end

HANDLERS.item_link = function(plan, body, step)
  local function machine(at, name)
    local spot = marked(plan, at)
    if not spot then return nil, "I have not marked " .. tostring(at) end
    local best, gap
    for _, candidate in ipairs(body.surface.find_entities_filtered{
      name = name, position = spot, radius = 1.5, force = body.force,
    }) do
      local dx, dy = candidate.position.x - spot.x, candidate.position.y - spot.y
      local distance = dx * dx + dy * dy
      if not gap or distance < gap then best, gap = candidate, distance end
    end
    if not best then return nil, name .. " was not built at " .. at end
    return best
  end
  local source, err = machine(step.from, step.source)
  if not source then return fail(plan, err) end
  local target, target_err = machine(step.to, step.target)
  if not target then return fail(plan, target_err) end
  local routed, route_err = Works.item_link(body, source, target, step.limit)
  if not routed then return fail(plan, route_err) end
  local belt, inserter = "transport-belt", "inserter"
  table.insert(plan.steps, plan.index + 1, {["do"] = "make", item = belt,
    count = routed.belts, radius = step.radius or 512})
  table.insert(plan.steps, plan.index + 2, {["do"] = "make", item = inserter,
    count = routed.inserters, radius = step.radius or 512})
  table.insert(plan.steps, plan.index + 3, {["do"] = "build_ghosts", search = step.search or 512})
  record(plan, "marked out", string.format("%d belts and %d inserters", routed.belts, routed.inserters))
  advance(plan)
end

HANDLERS.find_power = function(plan, body, step)
  local radius = step.radius or 256
  local engines = body.surface.find_entities_filtered{
    name = "steam-engine", position = body.position, radius = radius, force = body.force,
  }
  local poles = body.surface.find_entities_filtered{
    type = "electric-pole", position = body.position, radius = radius, force = body.force,
  }
  local best, best_gap, source
  for _, engine in ipairs(engines) do
    if engine.electric_network_id then
      for _, pole in ipairs(poles) do
        if pole.electric_network_id == engine.electric_network_id then
          local dx, dy = pole.position.x - body.position.x, pole.position.y - body.position.y
          local gap = dx * dx + dy * dy
          if not best_gap or gap < best_gap then best, best_gap, source = pole, gap, engine end
        end
      end
    end
  end
  if not best then return fail(plan, "no steam-powered pole nearby; build the steam block first") end
  local boiler = body.surface.find_entities_filtered{
    name = "boiler", position = source.position, radius = 32, force = body.force, limit = 1,
  }[1]
  if not boiler then return fail(plan, "steam engine has no boiler nearby to fuel") end
  mark(plan, step.as or "power_pole", {x = best.position.x, y = best.position.y})
  mark(plan, "power_engine", {x = source.position.x, y = source.position.y})
  mark(plan, "power_boiler", {x = boiler.position.x, y = boiler.position.y})
  record(plan, "found", "steam-powered pole")
  advance(plan)
end

-- Pick the site for a blueprint at run time: the shore nearest the coal, rather
-- than the shore nearest wherever the body happened to be standing.
HANDLERS.find_site = function(plan, body, step)
  local near = step.near and marked(plan, step.near) or body.position
  if not near then return fail(plan, "I do not know where to look for " .. tostring(step.what)) end
  -- When the directive carries a blueprint, a spot is only a site if everything
  -- the blueprint puts around the anchor fits there too. Choosing on the pump
  -- alone picked shores where the pole beside it landed in the water, and the
  -- stamp step then failed on a spot find_site had just approved.
  local accept = Works.blueprint_fits(body, step.blueprint, step.align)
  if step.what == "factory" then
    if not accept then return fail(plan, "factory layout is missing") end
    local spot
    if plan.name == "science-block" and crew().science_block_site then
      spot = crew().science_block_site
    else
      local other = step.between and marked(plan, step.between)
      if step.between and not other then return fail(plan, "I have not found " .. step.between .. " yet") end
      local centre = other and {x = (near.x + other.x) / 2, y = (near.y + other.y) / 2} or near
      spot = Works.factory_spot(body, centre, step.radius, accept, step.clearance)
    end
    if not spot then return fail(plan, "no clear place for the factory layout near the ore") end
    if plan.name == "science-block" then crew().science_block_site = spot end
    mark(plan, step.as or "factory", spot)
    record(plan, "found", "factory site")
    advance(plan)
    return
  end
  if plan.name == "science-block" and step.as == "block_power_site" and crew().science_block_power_site then
    mark(plan, step.as, crew().science_block_power_site)
    record(plan, "resumed", "power site")
    advance(plan)
    return
  end
  local spots = Works.pump_spots(body, near, step.radius, 1, accept)
  if #spots == 0 then
    return fail(plan, string.format("no %s within %d tiles of there%s", step.what or "site", step.radius or 64,
      accept and " where the whole layout fits" or ""))
  end
  local site = {x = spots[1].position.x, y = spots[1].position.y, direction = spots[1].direction}
  mark(plan, step.as or "site", site)
  if plan.name == "science-block" and step.as == "block_power_site" then crew().science_block_power_site = site end
  record(plan, "found", step.what or "site")
  advance(plan)
end

HANDLERS.drill_row = function(plan, body, step)
  local patch = marked(plan, step.patch or "coal")
  if not patch then return fail(plan, "I have not found that patch yet") end
  local row, err = Works.drill_row(body, {
    patch = patch, resource = step.resource, count = step.count, drill = step.drill,
    pole = step.pole, lane_belts = step.lane_belts,
  })
  if not row then return fail(plan, err) end
  if step.minimum and row.drills < step.minimum then
    return fail(plan, string.format("only %d of %d %s drills fit on this patch", row.drills, step.minimum, step.resource))
  end
  mark(plan, (step.as or "drills") .. "_lane_from", row.lane.from)
  mark(plan, (step.as or "drills") .. "_lane_to", row.lane.to)
  if row.lane.out then mark(plan, (step.as or "drills") .. "_lane_out", row.lane.out) end
  mark(plan, step.as or "drills", row.lane.from)
  if row.machines[1] then mark(plan, (step.as or "drills") .. "_machine", row.machines[1]) end
  local lines = crew().upkeep_lines or {}
  crew().upkeep_lines = lines
  if step.drill == "burner-mining-drill" then
    for _, position in ipairs(row.machines) do
      lines[#lines + 1] = {position = position, resource = step.resource,
        lane = {x = position.x - 0.5, y = position.y - 1.5}, mark = step.as or "drills"}
    end
  end
  plan.site = nil -- the site now spans both ends of the job
  record(plan, "marked out", string.format("%d drills", row.drills))
  advance(plan)
end

HANDLERS.belt_line = function(plan, body, step)
  local from = marked(plan, step.from)
  if not from then return fail(plan, "I do not know where to start the belt") end
  local target
  local at = marked(plan, step.to)
  if at then
    target = body.surface.find_entities_filtered{name = step.entity, position = at, radius = 0.5, force = body.force}[1]
    if not target then
      for _, candidate in ipairs(body.surface.find_entities_filtered{name = "entity-ghost", position = at, radius = 0.5, force = body.force}) do
        if candidate.ghost_name == step.entity then target = candidate break end
      end
    end
  else
    target = find_thing(plan, body, step.to, step.search)
  end
  if not target then return fail(plan, "there is no " .. tostring(step.to) .. " to belt into") end
  local run, err = Works.belt_line(body, {
    from = from, target = target, belt = step.belt, inserter = step.inserter, limit = step.limit,
  })
  if not run then return fail(plan, err) end
  for _, line in ipairs(crew().upkeep_lines or {}) do
    if step.from == line.mark .. "_lane_from" then line.target = target.position end
  end
  if step.auto_supply then
    local belt = step.belt or "transport-belt"
    local inserter = step.inserter or "inserter"
    table.insert(plan.steps, plan.index + 1, {["do"] = "make", item = belt,
      count = run.belts, radius = step.radius or 512})
    table.insert(plan.steps, plan.index + 2, {["do"] = "make", item = inserter,
      count = 1, radius = step.radius or 512})
    table.insert(plan.steps, plan.index + 3, {["do"] = "build_ghosts", search = step.search or 512})
  end
  record(plan, "marked out", string.format("%d belt tiles", run.length))
  advance(plan)
end

-- Join a drill row to a stamped ore entrance, either a belt or underground
-- entrance. Both ends are ghosts; the route only marks the missing belts.
HANDLERS.belt_link = function(plan, body, step)
  local from, to = marked(plan, step.from), marked(plan, step.to)
  if not (from and to) then return fail(plan, "I do not know both ends of the belt link") end
  local run, err = Works.belt_link(body, from, to, step.limit or 190)
  if not run then return fail(plan, err) end
  record(plan, "marked out", string.format("%d belts and %d underground ends", run.belts, run.undergrounds))
  advance(plan)
end

HANDLERS.upkeep_scan = function(plan, body, step)
  local issue, target, detail = Upkeep.scan(body, plan)
  if issue == "error" then return fail(plan, detail) end
  plan.upkeep_issue, plan.upkeep_target = issue, target
  record(plan, "inspected", detail)
  if issue ~= "none" then announce("line upkeep: " .. detail .. ".", "progress") end
  advance(plan)
end

HANDLERS.upkeep_fuel = function(plan, body, step)
  local machine = plan.upkeep_target
  if not (machine and machine.valid) then return advance(plan) end
  local fuel = machine.get_fuel_inventory()
  if not fuel or fuel.get_item_count("coal") >= 5 then return advance(plan) end
  if Hands.carrying(body, "coal") < 20 then
    table.insert(plan.steps, plan.index, {["do"] = "mine", resource = "coal", amount = 100, radius = 512})
    plan.step_started = game.tick
    return
  end
  mark(plan, "upkeep_fuel_target", {x = machine.position.x, y = machine.position.y})
  table.insert(plan.steps, plan.index + 1, {["do"] = "fuel_all", item = "coal", count = 50,
    minimum = 5, targets = {{at = "upkeep_fuel_target", name = machine.name}}})
  record(plan, "fuel", "topping up " .. machine.name)
  advance(plan)
end

HANDLERS.upkeep_collect = function(plan, body, step)
  local target = plan.upkeep_target
  local outcome, detail = Upkeep.collect(body, target)
  if outcome == "working" then return end
  if outcome == "error" then return fail(plan, detail) end
  plan.upkeep_collected[target.machine.unit_number] = true
  record(plan, "collected", detail)
  advance(plan)
end

HANDLERS.upkeep_repair = function(plan, body, step)
  local repair = plan.upkeep_target
  if not (repair and repair.drill and repair.drill.valid) then
    return fail(plan, "depleted burner drill disappeared before replacement")
  end
  local state, err = Works.replacement_drill(body, repair.line.resource,
    repair.drill.position, repair.line.lane, step.radius or 256)
  if not state then return fail(plan, err) end
  plan.upkeep_replacement = state
  plan.anchor = {x = repair.drill.position.x, y = repair.drill.position.y}
  plan.site = nil
  local additions = {
    {["do"] = "make", item = "electric-mining-drill", count = 1, radius = 512},
    {["do"] = "make", item = "transport-belt", count = body.get_item_count("transport-belt") + state.belts,
      radius = 512},
    {["do"] = "build_ghosts", search = 256},
    {["do"] = "power_link", radius = 512, types = {"mining-drill"}},
    {["do"] = "upkeep_finish"},
  }
  for offset, add in ipairs(additions) do table.insert(plan.steps, plan.index + offset, add) end
  record(plan, "marked out", string.format("electric %s drill and %d belts", repair.line.resource, state.belts))
  announce(string.format("replacing depleted %s drill with a powered electric drill and %d belts.",
    repair.line.resource, state.belts), "goal", "upkeep:" .. repair.line.resource)
  advance(plan)
end

HANDLERS.upkeep_finish = function(plan, body, step)
  local outcome, detail = Upkeep.finish(body, plan.upkeep_target, plan.upkeep_replacement)
  if outcome == "working" then return end
  if outcome == "error" then return fail(plan, detail) end
  record(plan, "replaced", detail)
  announce(detail .. ".", "milestone")
  plan.upkeep_replacement = nil
  advance(plan)
end

-- Connect machines that have no power to the powered network: one small-pole
-- line per machine from the nearest powered pole, then craft the poles (which
-- gathers the wood) and build them. Splices make + build_ghosts after itself.
HANDLERS.power_link = function(plan, body, step)
  local surface, force = body.surface, body.force
  local radius = tonumber(step.radius) or 96
  local pole = step.pole or "small-electric-pole"
  local area = {{body.position.x - radius, body.position.y - radius}, {body.position.x + radius, body.position.y + radius}}
  local powered = {}
  for _, source in pairs(surface.find_entities_filtered{area = area, force = force, type = {"generator", "solar-panel", "electric-energy-interface"}}) do
    if source.electric_network_id then powered[source.electric_network_id] = true end
  end
  if next(powered) == nil then return fail(plan, "there is no power source nearby to connect to") end
  local poles = {}
  for _, candidate in pairs(surface.find_entities_filtered{area = area, force = force, type = "electric-pole"}) do
    if candidate.electric_network_id and powered[candidate.electric_network_id] then poles[#poles + 1] = candidate end
  end
  if #poles == 0 then return fail(plan, "no pole on the powered network to start from") end
  local wanted = 0
  local linked = 0
  for _, machine in pairs(surface.find_entities_filtered{area = area, force = force, type = step.types or {"lab", "assembling-machine", "inserter", "mining-drill", "electric-turret", "radar"}}) do
    if machine.status == defines.entity_status.no_power then
      local best, best_gap
      for _, source in ipairs(poles) do
        local gap = (source.position.x - machine.position.x) ^ 2 + (source.position.y - machine.position.y) ^ 2
        if not best or gap < best_gap then best, best_gap = source, gap end
      end
      local run = Works.pole_line(body, {from = best.position, to = machine.position, pole = pole, spacing = tonumber(step.spacing) or 6, reach = 7})
      wanted = wanted + run.poles
      linked = linked + 1
    end
  end
  if linked == 0 then
    record(plan, "skipped", "every machine nearby already has power")
    advance(plan)
    return
  end
  local have = body.get_item_count(pole)
  local extra = {}
  if wanted > 0 then
    extra[#extra + 1] = {["do"] = "make", item = pole, count = wanted, radius = step.reach or 512}
  end
  extra[#extra + 1] = {["do"] = "build_ghosts", search = radius}
  for offset, add in ipairs(extra) do
    table.insert(plan.steps, plan.index + offset, add)
  end
  record(plan, "marked out", string.format("%d %s for %d unpowered machines (carrying %d)", wanted, pole, linked, have))
  advance(plan)
end

HANDLERS.pole_line = function(plan, body, step)
  local from = marked(plan, step.from)
  local to = marked(plan, step.to)
  if not from then
    local entity = find_thing(plan, body, step.from, step.search)
    from = entity and entity.position
  end
  if not (from and to) then return fail(plan, "I do not know where to run the poles between") end
  local run = Works.pole_line(body, {from = from, to = to, pole = step.pole, spacing = step.spacing})
  record(plan, "marked out", string.format("%d poles", run.poles))
  advance(plan)
end

-- "Make a stone furnace" is a want, not a plan. This turns it into one: work out
-- what it would take, subtract what is in its pockets, and splice the digging in
-- ahead of the crafting. The plan is data, so a step can write more steps.
local MAX_MAKE_SMELTS = 3

-- Reuse the smelt directive's physical loop when a recipe tree runs out of
-- plates. The bridge has already flattened includes by the time this code runs,
-- so this is the same furnace/mine/insert/wait/take/jump sequence as plain
-- smelt, with private labels and a target based on the actual shortfall.
local function splice_plate_smelting(plan, body, step, item, missing)
  local supported, unsupported = nil, {}
  for _, entry in ipairs(missing) do
    local recipe, ore = Craft.smelting(body.force, entry.name)
    local plate = entry.name == "iron-plate" or entry.name == "copper-plate"
    if not supported and plate and recipe and Craft.MINEABLE[ore] then
      supported = {plate = entry.name, ore = ore, count = entry.count}
    elseif not plate or not recipe or not Craft.MINEABLE[ore] then
      unsupported[#unsupported + 1] = string.format("%d %s", entry.count, entry.name)
    end
  end
  if #unsupported > 0 or not supported then
    local list = {}
    for _, entry in ipairs(missing) do list[#list + 1] = string.format("%d %s", entry.count, entry.name) end
    return nil, string.format("%s needs %s, and I cannot make those by hand",
      item, table.concat(list, ", "))
  end
  step.smelt_attempts = (step.smelt_attempts or 0) + 1
  if step.smelt_attempts > MAX_MAKE_SMELTS then
    return nil, string.format("%s still needs %s after %d smelting attempts",
      item, supported.plate, MAX_MAKE_SMELTS)
  end

  plan.make_smelt_id = (plan.make_smelt_id or 0) + 1
  local label = "__make_smelt_" .. plan.make_smelt_id
  local oven = label .. "_oven"
  local reach = step.radius or 512
  local target = Craft.carrying(body, supported.plate) + supported.count
  -- A craft can pause here after starting part of its batch. Its absolute
  -- target belongs to that step, not to the furnace craft inserted ahead of it.
  if step["do"] == "craft" then
    step.craft_target = plan.craft_target
    plan.craft_target, plan.craft_started = nil, nil
  end
  local steps = {
    {["do"] = "make", item = "stone-furnace", count = 1, radius = reach},
    {["do"] = "place", entity = "stone-furnace", near = "body", as = oven},
    {["do"] = "label", name = label},
    {["do"] = "mine", resource = "coal", item = "coal", amount = 15, radius = reach,
      when = {carrying = {item = "coal", less_than = 1}}},
    {["do"] = "mine", resource = supported.ore, item = supported.ore, amount = 25, radius = reach,
      when = {carrying = {item = supported.ore, less_than = 1}}},
    {["do"] = "insert", into = "stone-furnace", at = oven, item = "coal", count = 15,
      optional = true},
    {["do"] = "insert", into = "stone-furnace", at = oven, item = supported.ore, count = 25,
      optional = true},
    {["do"] = "wait", ticks = 600},
    {["do"] = "take", from = "stone-furnace", at = oven, item = supported.plate,
      optional = true},
    {["do"] = "jump", to = label, limit = (plan.jumps or 0) + 400,
      when = {carrying = {item = supported.plate, less_than = target}}},
  }
  for offset, extra in ipairs(steps) do table.insert(plan.steps, plan.index + offset - 1, extra) end
  plan.step_started = game.tick
  record(plan, "smelting", string.format("%d %s for %s", supported.count, supported.plate, item))
  announce(string.format("%s needs %d more %s -- smelting them first.",
    item, supported.count, supported.plate), "goal", "make:" .. item)
  return true
end

HANDLERS.make = function(plan, body, step)
  local item = step.item
  local count = step.count or 1
  if not item then return fail(plan, "make what?") end

  -- `count` is how many to end up carrying. What is already in the pockets is
  -- not made again, and what is still missing is budgeted as new crafts: the
  -- item itself must not be spent towards its own ingredients.
  local have = Craft.carrying(body, item)
  if have >= count then
    record(plan, "planned", item .. ": already carrying " .. have)
    advance(plan)
    return
  end
  local wanted = count - have

  local plan_for, err = Craft.requirements(body, item, wanted, true)
  if not plan_for then return fail(plan, err) end

  if #plan_for.cannot_make > 0 then
    local spliced, why = splice_plate_smelting(plan, body, step, item, plan_for.cannot_make)
    if not spliced then return fail(plan, why) end
    return
  end

  local inserted = {}
  for _, entry in ipairs(plan_for.mine) do
    inserted[#inserted + 1] =
    {
      ["do"] = "mine",
      resource = entry.mine.resource,
      kind = entry.mine.kind,
      amount = entry.count,
      radius = step.radius or 192,
      item = entry.name,
    }
  end
  inserted[#inserted + 1] = {["do"] = "craft", item = item, count = wanted}

  -- Splice them in directly after this step.
  for offset, extra in ipairs(inserted) do
    table.insert(plan.steps, plan.index + offset, extra)
  end

  if #plan_for.mine > 0 then
    local list = {}
    for _, entry in ipairs(plan_for.mine) do
      list[#list + 1] = string.format("%d %s", entry.count, entry.name)
    end
    announce(string.format("%d %s needs %s -- digging first.", wanted, item, table.concat(list, ", ")),
      "goal", "make:" .. item)
    record(plan, "planned", string.format("%s: mine %s", item, table.concat(list, ", ")))
  else
    announce(string.format("making %d %s from what I am carrying.", wanted, item), "goal", "make:" .. item)
    record(plan, "planned", item .. ": nothing to dig")
  end
  advance(plan)
end

HANDLERS.craft = function(plan, body, step)
  local item = step.item
  local wanted = step.count or 1
  local carrying = Craft.carrying(body, item)
  local busy = Craft.busy(body)
  if plan.craft_pending and not busy then
    -- Unattached characters consume ingredients and finish their queue, but
    -- Factorio does not record their output. Credit only the products that
    -- actually arrived, capped by the batches started, once per finished queue.
    local pending = plan.craft_pending
    local produced = math.min(pending.count, math.max(0, carrying - pending.before))
    plan.craft_pending = nil
    if produced > 0 and not body.player then
      body.force.get_item_production_statistics(body.surface).on_flow(item, produced)
      record(plan, "produced", string.format("%d %s", produced, item))
    end
  end
  -- `count` is how many MORE to craft, so the target is fixed on the way in and
  -- whatever was already carried does not satisfy it.
  plan.craft_target = plan.craft_target or step.craft_target or (carrying + wanted)
  if carrying >= plan.craft_target and not busy then
    Body.sign(nil)
    record(plan, "made", string.format("%d %s", carrying, item))
    announce(string.format("made %d %s.", wanted, item), "milestone")
    plan.craft_target, plan.craft_started, step.craft_target = nil, nil, nil
    advance(plan)
    return
  end

  if busy then
    Body.sign(string.format("crafting %s", item))
    plan.step_started = game.tick -- the queue is moving; that is progress
    return
  end

  local started, why, per_craft = Craft.begin(body, item, plan.craft_target - carrying)
  if started == 0 then
    -- A long craft can consume a little more than the initial expansion
    -- budgeted (notably recipes producing multiple items). Recheck what is in
    -- the pockets and gather only the remaining raw inputs before retrying.
    local needed = Craft.requirements(body, item, plan.craft_target - carrying, true)
    if needed and #needed.cannot_make > 0 then
      local spliced, reason = splice_plate_smelting(plan, body, step, item, needed.cannot_make)
      if not spliced then return fail(plan, reason) end
      return
    end
    if needed and #needed.mine > 0 then
      for index = #needed.mine, 1, -1 do
        local entry = needed.mine[index]
        table.insert(plan.steps, plan.index, {
          ["do"] = "mine", resource = entry.mine.resource, kind = entry.mine.kind,
          amount = entry.count, radius = step.radius or 512, item = entry.name,
        })
      end
      record(plan, "replenishing", item .. " ingredients")
      plan.step_started = game.tick
      return
    end
    return fail(plan, why or string.format("I cannot start crafting %s -- something is missing", item))
  end
  plan.craft_started = started
  plan.craft_pending = {before = carrying, count = started * per_craft}
  plan.step_started = game.tick
  Body.sign(string.format("crafting %s", item))
end

-- What is out there, as a report rather than a plan. Cheap, and the first thing
-- worth saying when you arrive somewhere new.
HANDLERS.survey = function(plan, body, step)
  local radius = step.radius or 512
  local lines = {}
  for item, source in pairs(Craft.MINEABLE) do
    local found = Works.find_resource(body, source.resource, radius, source.kind)
    if found then
      lines[#lines + 1] = string.format("%s %.0f tiles (%d tiles of it)", item, found.distance, found.tiles)
    end
  end
  table.sort(lines)
  if #lines == 0 then
    announce(string.format("nothing I can dig within %d tiles of here.", radius), "error", "nothing-to-dig")
  else
    announce("within reach: " .. table.concat(lines, ", ") .. ".", "reply")
  end
  record(plan, "surveyed", tostring(#lines) .. " materials")
  advance(plan)
end

-- Walking is how the map grows: a character charts the ground it covers. This
-- picks the least-visited direction and walks a leg into it.
HANDLERS.explore = function(plan, body, step)
  local distance = step.distance or 120
  local state = storage.crew
  state.explored = state.explored or {}

  if not plan.explore_target then
    plan.explore_gap = nil
    if step.target then
      plan.explore_target = step.target
      announce(string.format("looking for %s near %.0f,%.0f.",
        step.resource or "resources", step.target.x, step.target.y), "goal", "explore")
    else
      local least, least_count
      for heading = 0, 7 do
        local count = state.explored[heading] or 0
        if not least_count or count < least_count then least, least_count = heading, count end
      end
      state.explored[least] = (state.explored[least] or 0) + 1
      local angle = least * math.pi / 4
      plan.explore_target =
      {
        x = body.position.x + math.cos(angle) * distance,
        y = body.position.y + math.sin(angle) * distance,
      }
      announce(string.format("having a look %.0f tiles %s.", distance,
        ({"east", "south-east", "south", "south-west", "west", "north-west", "north", "north-east"})[least + 1]),
        "goal", "explore")
    end
  end

  local dx, dy = body.position.x - plan.explore_target.x, body.position.y - plan.explore_target.y
  local gap = math.sqrt(dx * dx + dy * dy)
  if gap <= 8 then
    Body.halt()
    Body.sign(nil)
    record(plan, "explored", string.format("%.0f tiles", distance))
    plan.explore_target = nil
    advance(plan)
    return
  end

  if not plan.explore_gap or gap < plan.explore_gap - 1 then
    plan.explore_gap = gap
    plan.step_started = game.tick
  elseif game.tick - plan.step_started > 60 * 20 then
    -- Blocked: that direction is a lake or a cliff face. Take what was charted
    -- on the way and stop, rather than grinding into it.
    Body.halt()
    Body.sign(nil)
    record(plan, "explored", "as far as I could get")
    plan.explore_target, plan.explore_gap = nil, nil
    advance(plan)
    return
  end

  Body.sign(string.format("exploring  %.0f tiles to go", gap))
  Body.walk_to(plan.explore_target)
end

-- Check the job actually did what it was for. An unattended loop that reports
-- "done" when the wire never reached is worse than one that admits it.
HANDLERS.check_power = function(plan, body, step)
  local area = site_of(plan, body, step.search or 160)
  local source = body.surface.find_entities_filtered{name = step.from, area = area, force = body.force}[1]
  local consumers = body.surface.find_entities_filtered{name = step.to, area = area, force = body.force}
  if not source or #consumers == 0 then
    return fail(plan, string.format("cannot check the wiring: no %s or no %s got built",
      tostring(step.from), tostring(step.to)))
  end
  local connected, total = 0, #consumers
  for _, consumer in pairs(consumers) do
    if consumer.electric_network_id and source.electric_network_id
      and consumer.electric_network_id == source.electric_network_id then
      connected = connected + 1
    end
  end
  if connected == 0 then
    return fail(plan, string.format("the %s are not on the %s's network -- the pole run did not join up",
      step.to, step.from))
  end
  record(plan, "checked", string.format("%d of %d %s powered", connected, total, step.to))
  if connected < total then
    announce(string.format("%d of the %d %s are not powered yet.", total - connected, total, step.to))
  end
  advance(plan)
end

HANDLERS.check_steam = function(plan, body, step)
  local engines = body.surface.find_entities_filtered{
    name = "steam-engine", area = plan.site or site_of(plan, body, 64), force = body.force,
  }
  if not engines[1] then return fail(plan, "no steam engine was built") end
  -- The site can hold an older block's engine too; any engine with steam passes.
  local steam
  for _, engine in pairs(engines) do
    local fluid = engine.get_fluid(1)
    if fluid and fluid.amount > 1 and not (steam and steam.amount >= fluid.amount) then steam = fluid end
  end
  if steam then
    record(plan, "checked", string.format("steam reached the engine: %.0f fluid", steam.amount))
    advance(plan)
    return
  end
  if game.tick - plan.step_started >= (step.ticks or 60 * 30) then
    return fail(plan, "steam did not reach the engine; check pump and boiler alignment")
  end
end

-- Observe actual machine production and lab consumption over game time. Hand
-- crafting never counts toward this test because the baseline is taken after
-- construction and no crafting step follows it.
HANDLERS.check_production = function(plan, body, step)
  local stats = body.force.get_item_production_statistics(body.surface)
  local item = step.item or "automation-science-pack"
  local assembler_at = marked(plan, step.assembler_at)
  local lab_at = marked(plan, step.lab_at)
  if not (assembler_at and lab_at) then return fail(plan, item .. " machines were not marked") end
  -- Marks can sit half a tile off a built machine's centre (see set_recipe).
  local function nearest(name, spot)
    local best, gap
    for _, candidate in pairs(body.surface.find_entities_filtered{name = name, position = spot, radius = 1.5, force = body.force}) do
      local d = (candidate.position.x - spot.x) ^ 2 + (candidate.position.y - spot.y) ^ 2
      if not gap or d < gap then best, gap = candidate, d end
    end
    return best
  end
  local assembler = nearest("assembling-machine-1", assembler_at)
  local lab = nearest("lab", lab_at)
  if not (assembler and lab) then return fail(plan, item .. " assembler or lab was not built") end
  if step.prerequisite_at and step.prerequisite_item then
    local prerequisite_at = marked(plan, step.prerequisite_at)
    local prerequisite = prerequisite_at and nearest("assembling-machine-1", prerequisite_at)
    if not prerequisite then return fail(plan, item .. " prerequisite assembler was not built") end
    local input = prerequisite.get_inventory(defines.inventory.crafter_input)
    if prerequisite.products_finished == 0 and
        (not input or input.get_item_count(step.prerequisite_item) == 0) then
      local recipe = prerequisite.get_recipe()
      return fail(plan, string.format("%s has not reached the %s assembler at %.1f,%.1f; check the copper drill, underground ore bus, copper furnace, and plate belt",
        step.prerequisite_item, recipe and recipe.name or "prerequisite",
        prerequisite.position.x, prerequisite.position.y))
    end
  end
  local produced = assembler.products_finished
  local consumed = stats.get_input_count(item)
  if not plan.production_baseline then
    plan.production_baseline = {tick = game.tick, produced = produced, consumed = consumed,
      lab_seen = lab.get_item_count(item) > 0,
      announced = game.tick, refuel_at = game.tick + (step.refuel_interval or 60 * 60 * 8)}
    announce("watching " .. item .. " production and lab consumption.", "progress")
  end
  local baseline = plan.production_baseline
  if lab.get_item_count(item) > 0 then baseline.lab_seen = true end
  local elapsed = game.tick - baseline.tick
  if elapsed >= (step.ticks or 60 * 60 * 30) then
    local made, used = produced - baseline.produced, consumed - baseline.consumed
    plan.production_baseline = nil
    if made < (step.minimum or 1) or used < 1 or not baseline.lab_seen then
      return fail(plan, string.format("%s stalled: this assembler made %d packs; labs consumed %d; this lab received packs: %s in %.0f minutes",
        item, made, used, tostring(baseline.lab_seen), elapsed / 3600))
    end
    record(plan, "verified", string.format("assemblers made %d %s; labs consumed %d", made, item, used))
    advance(plan)
    return
  end
  if step.refuel and game.tick >= baseline.refuel_at then
    baseline.refuel_at = game.tick + (step.refuel_interval or 60 * 60 * 8)
    table.insert(plan.steps, plan.index, {
      ["do"] = "fuel_all", item = "coal", count = 50, minimum = 20,
      auto_mine = step.refuel_mine, targets = step.refuel,
    })
    plan.step_started = game.tick
    announce("topping up science block fuel while the line runs.", "progress")
    return
  end
  if game.tick - baseline.announced >= 60 * 60 * 5 then
    baseline.announced = game.tick
    announce(string.format("%s: %d made, %d consumed in %.0f minutes.",
      item, produced - baseline.produced, consumed - baseline.consumed, elapsed / 3600), "progress")
  end
  plan.step_started = game.tick
end

-- Mine until it is carrying enough, or until the patch runs out. Progress keeps
-- the step alive, so a long dig does not look like a stall.
HANDLERS.mine = function(plan, body, step)
  local resource = step.resource or "coal"
  local kind = step.kind -- "type" for things like trees, which have many names
  -- "Fetch me a hundred coal" means a hundred more than it set off with, not
  -- "stop once you happen to be holding a hundred".
  local wanted = step.amount or 100

  -- A type search -- "tree" rather than "wood" -- cannot know what it yields
  -- until it has found one, and asking the inventory for "tree" is an error.
  local item = step.item
  if not item then
    if kind == "type" then
      local sample = Works.find_resource(body, resource, step.radius or 64, kind)
      local entity = sample and body.surface.find_entities_filtered
        {position = sample.position, radius = 1, type = resource, limit = 1}[1]
      if not entity then
        return fail(plan, "there is no " .. resource .. " around here")
      end
      item = Hands.product_of(entity)
    else
      item = Hands.product_of(resource)
    end
  end
  local carried = Hands.carrying(body, item)
  if not plan.mine_base then plan.mine_base = carried end
  local target = plan.mine_base + wanted

  if carried >= target then
    Body.sign(nil)
    Hands.stop_mining(body)
    Body.halt()
    record(plan, "mined", string.format("%d %s", carried - plan.mine_base, item))
    announce(string.format("got %d %s -- %d in hand.", carried - plan.mine_base, item, carried), "milestone")
    plan.mine_base, plan.mine_next, plan.mine_started, plan.mine_announced = nil, nil, nil, nil
    plan.mine_skip, plan.mine_skipped, plan.mine_towards, plan.mine_gap, plan.mine_since = nil, nil, nil, nil, nil
    advance(plan)
    return
  end

  -- Always swing at the closest ore to where it is standing, widening the search
  -- only when the near ones are gone.
  plan.mine_skip = plan.mine_skip or {}
  local closest = Works.nearest_minable(body, resource, kind, step.radius or 64, plan.mine_skip)

  if not closest then
    Body.sign(nil)
    Hands.stop_mining(body)
    Body.halt()
    if (plan.mine_skipped or 0) > 0 then
      return fail(plan, string.format("could not reach %s: %d nearby tiles were unreachable",
        resource, plan.mine_skipped))
    end
    if carried == 0 then
      return fail(plan, "there is no " .. resource .. " around here I can get to")
    end
    record(plan, "mined", string.format("%d %s, then the patch ran out", carried - (plan.mine_base or 0), item))
    announce(string.format("patch is gone; I got %d %s.", carried - (plan.mine_base or 0), item), "milestone")
    plan.mine_base = nil
    advance(plan)
    return
  end

  local reached, reason, position = Hands.reach_ore(body, closest)
  if not reached then
    if reason == "walking" then
      Body.sign(nil)
      Hands.stop_mining(body)
      -- Walking towards it is progress. A patch a couple of hundred tiles away
      -- is a long stroll, and a stroll is not a stall.
      local dx, dy = position.x - body.position.x, position.y - body.position.y
      local gap = math.sqrt(dx * dx + dy * dy)
      local key = string.format("%.1f,%.1f", position.x, position.y)
      -- Walking around something (a wreck, a lake) briefly takes the body
      -- further away in a straight line. Real ground covered is progress too;
      -- only a body that stays put is stuck.
      local here = body.position
      local moved = plan.mine_pos and math.sqrt((here.x - plan.mine_pos.x) ^ 2 + (here.y - plan.mine_pos.y) ^ 2) or 0
      if plan.mine_towards ~= key or not plan.mine_gap or gap < plan.mine_gap - 1 or moved >= MINE_MOVED_TILES then
        plan.mine_gap = math.min(gap, plan.mine_towards == key and plan.mine_gap or gap)
        plan.mine_towards, plan.mine_since = key, game.tick
        plan.mine_pos = {x = here.x, y = here.y}
        plan.step_started = game.tick
      elseif game.tick - (plan.mine_since or game.tick) > MINE_STUCK_TICKS then
        -- Fifteen seconds of no ground gained: that one is behind water or a
        -- cliff. Give up on it specifically and try the next nearest.
        plan.mine_skip[key] = true
        plan.mine_skipped = (plan.mine_skipped or 0) + 1
        plan.mine_gap, plan.mine_towards, plan.mine_since, plan.mine_pos = nil, nil, nil, nil
        record(plan, "skipped", "could not get to " .. key)
        if plan.mine_skipped >= MINE_UNREACHABLE_LIMIT then
          return fail(plan, string.format("could not reach %s after trying %d nearby tiles",
            resource, plan.mine_skipped))
        end
        plan.step_started = game.tick
        return
      end
      Body.sign(string.format("walking to the %s  %.0f tiles", item, gap))
      Body.walk_to(position, 1.5)
      return
    end
    return fail(plan, reason)
  end
  plan.mine_gap = nil
  Body.halt()

  -- Say how long this is going to take, once, and then how it is going. Three
  -- minutes of silent standing looks exactly like three minutes of being stuck.
  local interval_ticks = Hands.mining_ticks(closest)
  if not plan.mine_started then
    plan.mine_started = true
    plan.mine_announced = carried
    local seconds = math.floor((target - carried) * interval_ticks / 60)
    announce(string.format("digging %d %s -- about %d:%02d at hand-mining speed.",
      target - carried, item, math.floor(seconds / 60), seconds % 60), "goal", "dig:" .. item)
  end
  if carried - (plan.mine_announced or 0) >= math.max(10, math.floor(target / 4)) then
    plan.mine_announced = carried
    announce(string.format("%d of %d %s.", carried, target, item))
  end
  Body.sign(string.format("mining %s  %d/%d", item, carried, target))

  -- One swing per the ore's own mining time, so a hundred coal takes as long as
  -- a hundred coal should.
  if plan.mine_next and game.tick < plan.mine_next then return end
  plan.mine_next = game.tick + interval_ticks

  local mined, why = Hands.mine_one(body, closest)
  if not mined then
    Hands.stop_mining(body)
    return fail(plan, why)
  end
  plan.mine_skipped = 0
  plan.step_started = game.tick
end

HANDLERS.wait = function(plan, body, step)
  if game.tick - plan.step_started >= (step.ticks or 60) then advance(plan) end
end

function Plan.start(argument)
  local body = Body.get()
  if not body then return nil, "no body in the world; spawn one first" end

  -- A standing order is what to do when there is nothing else to do, so it must
  -- never shove aside work already under way. The mod refuses to *queue* one
  -- while busy, but a request queued a moment earlier is still waiting its turn
  -- when the daemon next drains the queue, and starting it there replaced the
  -- running directive -- which is why a build would craft its item and then
  -- wander off to dig coal without ever putting it down. Somebody asking
  -- directly still takes over; only automatic work defers.
  local running = crew().plan
  if argument.automatic and running and running.state == "running" then
    return nil, string.format("busy with %s", running.name)
  end

  local steps = argument.steps or {}
  if #steps == 0 then return nil, "that directive has no steps" end

  local short = Hands.missing(body, argument.requires or {})
  if #short > 0 then
    local list = {}
    for _, entry in pairs(short) do
      list[#list + 1] = string.format("%s x%d (have %d)", entry.name, entry.need, entry.have)
    end
    return nil, "I am short of " .. table.concat(list, ", ")
  end

  local state = crew()
  state.plan =
  {
    name = argument.name or "directive",
    automatic = argument.automatic == true,
    steps = steps,
    index = 1,
    state = "running",
    log = {},
    started = game.tick,
    step_started = game.tick,
  }
  Voice.forget("idle")
  announce(string.format("goal: %s -- %d steps.", state.plan.name, #steps),
    "goal", "goal:" .. state.plan.name)
  return state.plan
end

-- Auto mode only (/crew auto on). Standing orders are minutes apart by design,
-- so between them there is genuinely nothing on the list. In that mode it
-- rejoins whoever is playing rather than waiting motionless in a field, and says
-- why once. By default the crewmate simply waits where it is for direction.
function Plan.idle_follow()
  local body = Body.get()
  if not body or Body.busy() then return end
  local nearest, gap
  for _, player in ipairs(game.connected_players) do
    if player.character and player.surface == body.surface then
      local dx, dy = player.position.x - body.position.x, player.position.y - body.position.y
      local away = math.sqrt(dx * dx + dy * dy)
      if not gap or away < gap then nearest, gap = player, away end
    end
  end
  if not nearest then return end
  Body.follow(nearest)
  Body.say(string.format("nothing on my list -- tagging along with %s.", nearest.name), "goal", "idle")
end

function Plan.cancel()
  Body.sign(nil)
  local plan = crew().plan
  if plan and plan.state == "running" then
    plan.state = "cancelled"
    release(plan)
    Body.halt()
    announce("cancelled " .. plan.name .. ".", "milestone")
    return true
  end
  return false
end

Job.set_plan(Plan)

function Plan.status()
  local plan = crew().plan
  if not plan then return {state = "idle"} end
  local step = plan.steps[plan.index]
  return
  {
    name = plan.name,
    state = plan.state,
    step = plan.index,
    steps = #plan.steps,
    doing = step and step["do"] or nil,
    error = plan.error,
    elapsed = game.tick - plan.started,
    log = plan.log,
  }
end

-- Anything that needs doing once after a load hangs off the tick handler that is
-- always registered, because registering a new one on load breaks multiplayer.
local once = {}
local done_once = false

function Plan.on_first_tick(action)
  once[#once + 1] = action
end

local function tick_body()
  -- What it does when nobody has asked for anything. Both of these are cheap
  -- checks and neither of them asks anything outside the game.
  local running = crew().plan and crew().plan.state == "running"
  local ok_, err_ = pcall(Personality.steer_research, game.forces.player, running)
  if not ok_ then log("crewmate: steer_research failed: " .. tostring(err_)) end
  ok_, err_ = pcall(Personality.standing_orders, game.forces.player, running)
  if not ok_ then log("crewmate: standing_orders failed: " .. tostring(err_)) end
  -- A job the player asked for sequences its own directives; it only looks at
  -- the state of the last one, so it runs whether or not a plan is going.
  local job_ok, job_err = pcall(Job.tick)
  if not job_ok then
    log("crewmate: job failed: " .. tostring(job_err))
    pcall(Job.abort, "something went wrong inside me: " .. tostring(job_err))
  end

  local plan = crew().plan
  if not plan or plan.state ~= "running" then
    -- Waiting for direction means standing where it is. Tagging along between
    -- jobs is a volunteered action, so it belongs to auto mode only.
    if Personality.auto() then Plan.idle_follow() end
    return
  end

  local body = Body.get()
  if not body then return fail(plan, "I lost my body") end

  local step = plan.steps[plan.index]
  local budget = STEP_TIMEOUT
  if step and step["do"] == "build_ghosts" then budget = BUILD_TIMEOUT end
  if step and step["do"] == "refuel_grid" then budget = 60 * 60 * 8 end
  if step and step["do"] == "creep" then budget = 60 * 60 * 20 end
  if game.tick - plan.step_started > budget then
    local where = ""
    if step and step["do"] == "build_ghosts" then
      local ghosts = body.surface.find_entities_filtered{name = "entity-ghost", force = body.force, area = plan.site}
      local nearest
      for _, ghost in pairs(ghosts) do
        local dx, dy = ghost.position.x - body.position.x, ghost.position.y - body.position.y
        local gap = math.sqrt(dx * dx + dy * dy)
        if not nearest or gap < nearest.gap then
          nearest = {gap = gap, name = ghost.ghost_name, x = ghost.position.x, y = ghost.position.y}
        end
      end
      if nearest then
        where = string.format(" -- %d ghosts left, nearest is a %s %.0f tiles away at %.0f,%.0f (I reach %d) and I am at %.0f,%.0f",
          #ghosts, nearest.name, nearest.gap, nearest.x, nearest.y, body.build_distance, body.position.x, body.position.y)
      else
        where = " -- no ghosts left to build, which should have finished the step"
      end
    elseif step and step["do"] == "mine" then
      where = string.format(" -- I am at %.0f,%.0f%s", body.position.x, body.position.y,
        plan.mine_gap and string.format(" and still %.0f tiles short of it", plan.mine_gap) or "")
    elseif step and step.x then
      local dx, dy = body.position.x - step.x, body.position.y - step.y
      where = string.format(" -- I am %.0f tiles from %.0f,%.0f and not getting closer",
        math.sqrt(dx * dx + dy * dy), step.x, step.y)
    end
    return fail(plan, string.format("step %d (%s) took too long%s",
      plan.index, step and step["do"] or "?", where))
  end

  if not step then return finish(plan) end

  local handler = HANDLERS[step["do"] == "goto" and "goto_position" or step["do"]]
  if not handler then return fail(plan, "I do not know how to " .. tostring(step["do"])) end

  -- A step with an unmet condition is simply not this step's turn.
  local met, detail = Conditions.hold(plan, body, step["when"])
  if not met then
    record(plan, "skipped", string.format("%s (%s)", step["do"], tostring(detail)))
    advance(plan)
    return
  end

  -- Handlers run four times per second. A splice can replace the step
  -- without changing its index, so compare the actual step as well.
  if plan.reported_step ~= step or plan.reported_index ~= plan.index then
    plan.reported_step, plan.reported_index = step, plan.index
    local verb = step["do"]
    if verb ~= "label" and verb ~= "jump" and verb ~= "say" then
      announce(work_line(plan, step), "work")
    end
  end
  local ok, err = pcall(handler, plan, body, step)
  if not ok then fail(plan, tostring(err)) end
end

script.on_nth_tick(TICK_RATE, function()
  if not done_once then
    done_once = true
    for _, action in ipairs(once) do pcall(action) end
  end
  Body.each(tick_body)
end)

return Plan
