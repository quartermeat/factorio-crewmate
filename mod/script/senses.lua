-- Senses: everything the crewmate can report about the world, shaped into
-- plain tables that the bridge turns into JSON.

local Body = require("script.body")

local Owner = require("script.owner")
local Senses = {}

local CHAT_HISTORY = 50
local LOOK_LIMIT = 60
local STATUS_SAMPLE = 2000

local PROBLEM_STATUSES =
{
  no_power = true,
  low_power = true,
  no_fuel = true,
  no_ingredients = true,
  item_ingredient_shortage = true,
  fluid_ingredient_shortage = true,
  full_output = true,
  no_minable_resources = true,
  missing_required_fluid = true,
  missing_science_packs = true,
  no_ammo = true,
  not_connected_to_rail = true,
  frozen = true,
}

local status_names = {}
for name, value in pairs(defines.entity_status) do status_names[value] = name end

local function crew()
  storage.crew = storage.crew or {}
  return storage.crew
end

function Senses.remember_chat(player_name, message, from_player)
  local function append(state)
    state.chat = state.chat or {}
    state.chat_sequence = (state.chat_sequence or 0) + 1
    local entry = {seq = state.chat_sequence, tick = game.tick, who = player_name, message = message}
    table.insert(state.chat, entry)
    while #state.chat > CHAT_HISTORY do table.remove(state.chat, 1) end
    if from_player then
      state.chat_recent = state.chat_recent or {}
      table.insert(state.chat_recent, entry)
      while #state.chat_recent > CHAT_HISTORY do table.remove(state.chat_recent, 1) end
    end
    return entry
  end
  local entry = append(crew())
  storage.mate = storage.mate or {}
  append(storage.mate)
  storage.guard = storage.guard or {}
  append(storage.guard)
  return entry
end

-- Independent of hear's drain. A slow model can resume from its last sequence,
-- while both readers see at most the most recent fifty lines.
function Senses.chat_after(sequence)
  local state = crew()
  local recent = {}
  for _, entry in ipairs(state.chat_recent or {}) do
    if entry.seq > (sequence or 0) then recent[#recent + 1] = entry end
  end
  return {tick = game.tick, sequence = state.chat_sequence or 0, heard = recent}
end

function Senses.epm_chat_after(sequence)
  local feed = Senses.chat_after(sequence)
  for _, entry in ipairs(crew().epm_private or {}) do
    if entry.seq > (sequence or 0) then feed.heard[#feed.heard + 1] = entry end
  end
  table.sort(feed.heard, function(a, b) return a.seq < b.seq end)
  return feed
end

-- Chat is drained rather than read: each call returns what has been said since
-- the last one, so the agent is not re-reading old lines every poll.
function Senses.hear()
  local state = crew()
  local heard = state.chat or {}
  state.chat = {}
  return {tick = game.tick, heard = heard}
end

local function inventory_of(entity)
  local contents = {}
  local inventory = entity.get_main_inventory()
  if not inventory then return contents end
  for _, item in pairs(inventory.get_contents()) do
    contents[#contents + 1] = {name = item.name, count = item.count, quality = item.quality}
  end
  return contents
end

-- Factorio's flow statistics name things from the statistics' point of view:
-- input_counts is what was PRODUCED and output_counts is what was CONSUMED.
-- Those dictionaries are lifetime totals, so the last minute comes from
-- get_flow_count at one-minute precision, for every item ever seen.
local function top_flows(stats, category, limit)
  local seen = category == "input" and stats.input_counts or stats.output_counts
  local items = {}
  for name in pairs(seen) do
    local count = stats.get_flow_count{name = name, category = category,
      precision_index = defines.flow_precision_index.one_minute, count = true}
    count = math.floor(count + 0.5)
    if count > 0 then items[#items + 1] = {name = name, count = count} end
  end
  table.sort(items, function(a, b) return a.count > b.count end)
  local top = {}
  for index = 1, math.min(limit, #items) do top[index] = items[index] end
  return top
end

-- Machine trouble, counted directly off entity status rather than off player
-- alerts, so it works on a server with nobody logged in.
local function troubles(surface, force)
  local machines = surface.find_entities_filtered
  {
    type = {"assembling-machine", "furnace", "mining-drill", "lab", "ammo-turret", "boiler", "reactor"},
    force = force,
    limit = STATUS_SAMPLE,
  }
  local tally, total = {}, 0
  for _, machine in pairs(machines) do
    local status = status_names[machine.status]
    if status and PROBLEM_STATUSES[status] then
      tally[status] = (tally[status] or 0) + 1
      total = total + 1
    end
  end
  local problems = {}
  for status, count in pairs(tally) do problems[#problems + 1] = {status = status, count = count} end
  table.sort(problems, function(a, b) return a.count > b.count end)
  return {sampled = #machines, affected = total, problems = problems}
end

function Senses.status()
  local force = game.forces.player
  local body = Body.get()
  local surface = body and body.surface or game.surfaces.nauvis

  local players = {}
  for _, player in pairs(game.connected_players) do
    players[#players + 1] =
    {
      name = player.name,
      surface = player.surface.name,
      position = player.position,
      health = player.character and player.character.health or nil,
    }
  end

  local research = nil
  if force.current_research then
    research =
    {
      name = force.current_research.name,
      progress = math.floor(force.research_progress * 1000) / 10,
      queued = #force.research_queue,
    }
  end

  local items = force.get_item_production_statistics(surface)
  local state = crew()

  return
  {
    tick = game.tick,
    body = body and
    {
      name = Body.name(),
      surface = body.surface.name,
      position = body.position,
      health = body.health,
      max_health = body.max_health,
      sign = Body.showing(),
      walking = body.walking_state and body.walking_state.walking or false,
      doing = state.follow and ("following " .. (game.get_player(state.follow) and game.get_player(state.follow).name or "?"))
              or state.goal and string.format("walking to %.0f,%.0f", state.goal.x, state.goal.y)
              or "idle",
      inventory = inventory_of(body),
      path = {waypoints = state.path and #state.path or 0, step = state.path_step or 0,
        pending = state.path_request ~= nil, last = state.path_result or "none"},
    } or {missing = true, respawn_in = state.respawn_at and (state.respawn_at - game.tick) or nil},
    players = players,
    research = research,
    pollution = math.floor(surface.get_total_pollution()),
    produced_last_minute = top_flows(items, "input", 12),
    consumed_last_minute = top_flows(items, "output", 12),
    machines = troubles(surface, force),
    platforms = (function()
      local list = {}
      for _, platform in pairs(force.platforms or {}) do
        if platform.valid then
          list[#list + 1] =
          {
            name = platform.name,
            location = platform.space_location and platform.space_location.name or "in transit",
            speed = math.floor((platform.speed or 0) * 100) / 100,
          }
        end
      end
      return list
    end)(),
  }
end

-- Looking around: what is actually near the body, as counts plus the closest
-- handful of each interesting thing.
function Senses.look(radius)
  local body = Body.get()
  if not body then return {error = "no body in the world"} end
  radius = math.min(radius or 32, 128)

  local surface = body.surface
  local found = surface.find_entities_filtered{position = body.position, radius = radius}
  local counts, notable = {}, {}
  for _, entity in pairs(found) do
    if entity ~= body and entity.name ~= "character-corpse" then
      counts[entity.name] = (counts[entity.name] or 0) + 1
      if #notable < LOOK_LIMIT and entity.type ~= "simple-entity" and entity.type ~= "tree" then
        notable[#notable + 1] =
        {
          name = entity.name,
          type = entity.type,
          position = {x = math.floor(entity.position.x * 10) / 10, y = math.floor(entity.position.y * 10) / 10},
          status = entity.status and status_names[entity.status] or nil,
          health = entity.health and entity.max_health and entity.health < entity.max_health
                   and math.floor(entity.health) or nil,
        }
      end
    end
  end

  local summary = {}
  for name, count in pairs(counts) do summary[#summary + 1] = {name = name, count = count} end
  table.sort(summary, function(a, b) return a.count > b.count end)

  local resources = {}
  for _, patch in pairs(surface.find_entities_filtered{position = body.position, radius = radius, type = "resource"}) do
    resources[patch.name] = (resources[patch.name] or 0) + patch.amount
  end

  return
  {
    from = body.position,
    radius = radius,
    counts = summary,
    notable = notable,
    resources = resources,
  }
end

-- A real screenshot has to be rendered by a graphical client: a headless server
-- has no renderer, so this asks a connected player's game to take it.
function Senses.screenshot(options)
  options = options or {}
  local body = Body.get()
  local player = game.get_player(options.player or 1)
  if not player or not player.connected then
    return {error = "no connected player to render the shot; a graphical client must be joined"}
  end
  local position = options.position or (body and body.position) or player.position
  local surface = body and body.surface or player.surface
  local width, height, zoom = options.width or 1280, options.height or 720, options.zoom or 0.6
  local path = options.path or "crewmate/view.png"
  if options.overview then
    local machines = surface.find_entities_filtered{force = player.force, type = {
      "assembling-machine", "furnace", "mining-drill", "lab", "rocket-silo", "agricultural-tower"}}
    if #machines == 0 then return {error = "no production machines on " .. surface.name} end
    local left, top, right, bottom = math.huge, math.huge, -math.huge, -math.huge
    for _, machine in pairs(machines) do
      local box = machine.bounding_box
      left, top = math.min(left, box.left_top.x), math.min(top, box.left_top.y)
      right, bottom = math.max(right, box.right_bottom.x), math.max(bottom, box.right_bottom.y)
    end
    position = {x = (left + right) / 2, y = (top + bottom) / 2}
    width, height = options.width or 4096, options.height or 2160
    zoom = math.min(1, width / (32 * (right - left + 12)), height / (32 * (bottom - top + 12)))
    path = options.path or "crewmate/production.png"
  end
  game.take_screenshot
  {
    by_player = player,
    surface = surface,
    position = position,
    resolution = {width, height},
    zoom = zoom,
    show_entity_info = true,
    show_gui = false,
    hide_clouds = true,
    path = path,
  }
  return {rendered_by = player.name, position = position, path = "script-output/" .. path}
end

local function addressed(player, message, direct, bot)
  local state = crew()
  state.chat_sequence = (state.chat_sequence or 0) + 1
  state.epm_private = state.epm_private or {}
  table.insert(state.epm_private, {seq = state.chat_sequence, tick = game.tick, who = player.name,
    direct = direct, bot = bot, message = message})
  while #state.epm_private > CHAT_HISTORY do table.remove(state.epm_private, 1) end
end

script.on_event(defines.events.on_console_chat, function(event)
  local player = event.player_index and game.get_player(event.player_index)
  local name, text = event.message:match("^%s*(%a+)%s*[,:]%s*(.-)%s*$")
  local bot = name and name:lower()
  if bot == "crew" or bot == "mate" or bot == "guard" or bot == "brute" then
    if player and Owner.matches(player) then
      if not (Senses.chat_hook and Senses.chat_hook(player, event.message)) then
        addressed(player, text, false, bot)
      end
    end
    return
  end
  -- Keep hear's server-message behavior; only actual player chat reaches the
  -- local model. game.print (Crew's own voice) has no player.
  local entry = Senses.remember_chat(player and player.name or "server", event.message, player ~= nil)
  -- The mod answers a plain-chat summon itself (see api.lua). A line it handled
  -- is marked, so the bridge does not act on it a second time.
  if player and Senses.chat_hook and Senses.chat_hook(player, event.message) then
    entry.handled = true
  end
end)

-- Only an actual player can originate a private coordinator message.
commands.add_command("epm", "Privately address the linked coordinator.", function(command)
  local player = command.player_index and game.get_player(command.player_index)
  if not player then return end
  if not command.parameter or command.parameter:match("^%s*$") then
    player.print("Usage: /epm <message>")
    return
  end
  addressed(player, command.parameter, true)
end)

return Senses
