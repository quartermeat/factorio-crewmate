-- A read-only view of Crew for a dedicated connected player. The player's
-- original character is retained in storage and reattached on camera_stop.
local Owner = require("script.owner")
local Body = require("script.body")
local Camera = {}

local DEFAULT_ZOOM = 0.6
local TARGETS = {"crew", "mate", "guard", "brute"}

local function entries()
  storage.crew = storage.crew or {}
  storage.crew.cameras = storage.crew.cameras or {}
  return storage.crew.cameras
end

local function camera_state(player, entry)
  return {
    player = player.name ~= "" and player.name or Owner.name,
    following = entry and entry.following or false,
    connected = player.connected,
    controller = player.connected and player.controller_type or nil,
    manual = entry and entry.manual or false,
    position = player.position,
    zoom = entry and entry.zoom or nil,
    target = entry and entry.target or "crew",
    has_original_character = entry and entry.character ~= nil and entry.character.valid or false,
  }
end

local function body_of(name)
  if name == "crew" then return Body.get() end
  return Body.with(name, Body.get)
end

local function point_at_crew(player, entry)
  if entry and entry.manual then return end
  local body = body_of(entry and entry.target or "crew")
  if not body then return end
  if player.surface ~= body.surface or
      math.abs(player.position.x - body.position.x) > 0.05 or
      math.abs(player.position.y - body.position.y) > 0.05 then
    player.teleport(body.position, body.surface)
  end
end

local function activate(player, entry)
  if not player.connected then return end
  if player.controller_type ~= defines.controllers.spectator then
    -- Only a normal character can enter camera mode. In particular, do not
    -- replace an editor/god controller or a remote view with hidden state.
    if player.controller_type ~= defines.controllers.character then return end
    entry.character = player.character
    entry.original_controller = player.controller_type
    player.set_controller{type = defines.controllers.spectator}
  end
  if player.controller_type == defines.controllers.spectator then
    player.zoom = entry.zoom
    point_at_crew(player, entry)
  end
end

-- Move a following camera to the next body that exists.
function Camera.next(name)
  if type(name) ~= "string" or name == "" then return nil, "player name is required" end
  local player = Owner.resolve(name)
  if not player then return nil, "unknown player: " .. name end
  local entry = entries()[player.index]
  if not (entry and entry.following) then return nil, name .. " is not a camera; call camera_follow first" end
  local current = 1
  for i, target in ipairs(TARGETS) do if target == (entry.target or "crew") then current = i end end
  for step = 1, #TARGETS do
    local candidate = TARGETS[(current + step - 1) % #TARGETS + 1]
    if body_of(candidate) then
      entry.manual = false
      entry.target = candidate
      activate(player, entry)
      return camera_state(player, entry)
    end
  end
  return camera_state(player, entry)
end

function Camera.follow(name, zoom, target)
  if type(name) ~= "string" or name == "" then return nil, "player name is required" end
  local player = Owner.resolve(name)
  if not player then return nil, "unknown player: " .. name end
  if zoom ~= nil and (type(zoom) ~= "number" or zoom ~= zoom or zoom <= 0 or zoom > 4) then
    return nil, "zoom must be greater than 0 and at most 4"
  end
  if player.connected and player.controller_type ~= defines.controllers.character and
      player.controller_type ~= defines.controllers.spectator then
    return nil, "player must have a character or be a spectator"
  end
  local list = entries()
  local entry = list[player.index] or {}
  entry.manual = false
  entry.following = true
  entry.zoom = zoom or entry.zoom or DEFAULT_ZOOM
  if target ~= nil then
    local known = false
    for _, name in ipairs(TARGETS) do if name == target then known = true end end
    if not known then return nil, "target must be crew, mate, guard or brute" end
    entry.target = target
  end
  list[player.index] = entry
  activate(player, entry)
  return camera_state(player, entry)
end

local function restore(player, entry)
  if not player.connected then return false end
  if entry.character and entry.character.valid then
    player.set_controller{type = defines.controllers.character, character = entry.character}
  end
  return true
end

function Camera.stop(name)
  if type(name) ~= "string" or name == "" then return nil, "player name is required" end
  local player = Owner.resolve(name)
  if not player then return nil, "unknown player: " .. name end
  local list = entries()
  local entry = list[player.index]
  if entry then
    entry.following = false
    if restore(player, entry) then list[player.index] = nil end
  end
  return camera_state(player, list[player.index])
end

function Camera.navigate(args)
  if type(args.player) ~= "string" or args.player == "" then return nil, "player name is required" end
  local player = Owner.resolve(args.player)
  local entry = player and entries()[player.index]
  if not (entry and entry.following and player.connected and player.controller_type == defines.controllers.spectator) then
    return nil, "spectator camera required"
  end
  local dx, dy, wheel = args.dx or 0, args.dy or 0, args.wheel or 0
  for _, value in ipairs({dx, dy, wheel}) do
    if type(value) ~= "number" or value ~= value or math.abs(value) > 8 then return nil, "invalid navigation delta" end
  end
  if wheel ~= 0 then
    entry.zoom = math.max(0.15, math.min(4, entry.zoom * 1.20 ^ wheel))
    player.zoom = entry.zoom
  end
  if dx ~= 0 or dy ~= 0 then
    local pos = player.position
    entry.manual = true
    player.teleport({pos.x + dx / entry.zoom, pos.y + dy / entry.zoom})
  end
  return camera_state(player, entry)
end

function Camera.status(name)
  if type(name) ~= "string" or name == "" then return nil, "player name is required" end
  local player = Owner.resolve(name)
  if not player then return nil, "unknown player: " .. name end
  return camera_state(player, entries()[player.index])
end

function Camera.joined(event)
  local player = game.get_player(event.player_index)
  local entry = entries()[event.player_index]
  if not entry then return end
  if entry.following then
    activate(player, entry)
  elseif restore(player, entry) then
    entries()[event.player_index] = nil
  end
end

script.on_nth_tick(6, function()
  -- Both managed clients use the owner slot. Also cover explicitly followed cameras.
  for _, player in pairs(game.connected_players) do
    local camera = entries()[player.index]
    if (Owner.matches(player) or (camera and camera.following)) and not player.game_view_settings.show_entity_info then
      player.game_view_settings.show_entity_info = true
    end
  end
  for index, entry in pairs(entries()) do
    if entry.following then
      local player = game.get_player(index)
      if player and player.connected then
        if player.controller_type ~= defines.controllers.spectator then activate(player, entry) end
        if player.controller_type == defines.controllers.spectator then point_at_crew(player, entry) end
      end
    end
  end
end)

return Camera
