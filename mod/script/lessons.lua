local Help = require("script.help")
-- Observe the owner's actions only. Nothing here directs a body or reads chat.
local Owner = require("script.owner")
local Lessons = {}
local events = defines.events
local trace, plan = "crewmate/lessons.jsonl", "crewmate/build-plan.md"

local function append(path, line)
  local ok, err = pcall(helpers.write_file, path, line .. "\n", true, 0)
  if not ok then log("crewmate lessons: " .. tostring(err)) end
end

-- Keep a single run in the save. A long belt drag costs one plan line per
-- flush interval, and exact individual positions remain in the JSONL.
local function flush()
  local s = storage.lessons
  if not s or not s.run then return end
  local r = s.run
  s.run = nil
  local function point(p) return ("(%g, %g)"):format(p.x, p.y) end
  local where = point(r.position)
  if r.last then where = where .. " to " .. point(r.last) end
  local facing = r.direction and (" facing " .. r.direction) or ""
  local recipe = r.recipe and (" · recipe " .. r.recipe) or ""
  append(plan, ("1. Tick %d · %s %d × %s%s%s on %s at %s%s"):format(
    r.tick, r.kind, r.count, r.entity or r.item, facing, recipe, r.surface, where,
    r.first and " **(first build this session)**" or ""))
end
script.on_nth_tick(300, function()
  local ok, err = pcall(flush)
  if not ok then log("crewmate lesson summary: " .. tostring(err)) end
end)

local function record(player, r, target)
  local s = storage.lessons
  if not s or r.kind == "join" then
    flush()
    local seed = (game.surfaces.nauvis or game.surfaces[1]).map_gen_settings.seed
    storage.lesson_open = nil
    s = {seed = seed, built = {}}
    storage.lessons = s
    append(plan, ("\n## quartermeat · seed %d · tick %d\n\nObserved actions in order. Facing 0 north, 4 east, 8 south, 12 west.\n"):format(seed, game.tick))
    append(trace, helpers.table_to_json{kind = "join", seed = seed, tick = game.tick,
      player = Owner.name, surface = player.surface.name, position = player.position})
    if r.kind == "join" then return end
  end
  target = target or player
  r.tick, r.seed, r.player = game.tick, s.seed, Owner.name
  r.position, r.surface = target.position, target.surface.name
  r.count = r.count or 1
  if r.kind == "build" and not s.built[r.entity] then
    s.built[r.entity], r.first = true, true
  end
  append(trace, helpers.table_to_json(r))
  local prev = s.run
  if prev and prev.kind == r.kind and prev.entity == r.entity and prev.item == r.item
      and prev.surface == r.surface and prev.direction == r.direction and prev.recipe == r.recipe then
    prev.count = prev.count + r.count
    prev.last = r.position
  else
    flush()
    s.run = r
  end
end

local function recipe(entity)
  if entity.type == "assembling-machine" or entity.type == "rocket-silo" then
    local current = entity.get_recipe()
    return current and current.name or "none"
  end
end

local actions = {
  [events.on_built_entity] = "build", [events.on_player_mined_entity] = "remove",
  [events.on_player_rotated_entity] = "rotate", [events.on_player_flipped_entity] = "flip",
  [events.on_blueprint_settings_pasted] = "configure",
  [events.on_entity_settings_pasted] = "configure", [events.on_gui_closed] = "configure",
}

local function observe(event, player)
  if not player or not Owner.matches(player) then return end
  local id = event.name
  if id == events.on_player_joined_game then
    return record(player, {kind = "join"})
  elseif id == events.on_player_crafted_item then
    local item = event.item_stack
    return record(player, {kind = "craft", item = item.name, count = item.count, recipe = event.recipe.name})
  end
  local e = event.entity or event.destination
  if not e or not e.valid or e.type == "resource" or e.type == "tree" or e.type == "simple-entity" then return end
  local current = recipe(e)
  if id == events.on_gui_opened then
    storage.lesson_open = current and {entity = e, recipe = current}
    return
  elseif id == events.on_gui_closed then
    local old = storage.lesson_open
    storage.lesson_open = nil
    if not old or old.entity ~= e or old.recipe == current then return end
  end
  local kind, name = actions[id], e.name
  if e.type == "entity-ghost" then
    name = e.ghost_name
    kind = kind == "build" and "plan" or kind .. " ghost"
  end
  record(player, {kind = kind, entity = name, direction = e.direction, recipe = current}, e)
end

function Lessons.observe(event)
  if not event.player_index then return end -- Blueprint pastes can lack a player.
  local ok, err = pcall(observe, event, game.get_player(event.player_index))
  if not ok then log("crewmate lessons: " .. tostring(err)) end
end

script.on_event({events.on_built_entity, events.on_player_mined_entity, events.on_player_rotated_entity,
  events.on_player_flipped_entity, events.on_blueprint_settings_pasted, events.on_entity_settings_pasted,
  events.on_gui_opened, events.on_player_crafted_item}, Lessons.observe)
script.on_event(events.on_gui_closed, function(event)
  Lessons.observe(event)
  Help.closed(event)
end)
return Lessons
