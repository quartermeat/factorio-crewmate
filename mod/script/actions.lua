local Owner = require("script.owner")
local Actions = {}

local ink, steel, edge = {0.06,0.055,0.05}, {0.48,0.61,0.68}, {0.91,0.97,1}
local leather, brass = {0.53,0.25,0.09}, {1,0.69,0.22}

-- Two-tick strokes expire automatically, even on disconnection or controller
-- changes. Work in tool coordinates (along the shaft, across the blade).
function Actions.draw(body, target, kind, age)
  local pos = body.position
  local dx, dy = target.x - pos.x, target.y - pos.y
  local side = dx < 0 and -1 or 1
  local aim = math.atan2(dy, math.abs(dx))
  local impact = kind == "build" and 12 or 20
  local t = age - impact
  local lift
  if t < -8 then
    lift = 0.65 + 0.35 * math.sin(age / (impact - 8) * math.pi / 2)
  elseif t < 0 then
    lift = 1 - ((t + 8) / 8)^2
  else
    lift = 0.65 * (1 - math.cos(math.min(t / 9, 1) * math.pi)) / 2
  end
  local angle = aim - (1.75 + aim * 0.40) * lift
  local x, y = math.cos(angle), math.sin(angle)
  local function point(a, b)
    return {type = "entity", entity = body, offset = {side * (0.10 + a*x - b*y), -0.77 + a*y + b*x}}
  end
  local function stroke(a,b,c,d,width,color)
    rendering.draw_line{surface = body.surface, from = point(a,b), to = point(c,d),
      width = width, color = color, time_to_live = 2}
  end

  -- Cuff, haft and gloved hand.
  stroke(0,0,0.42,0,10,ink)
  stroke(0,0,0.42,0,7,leather)
  stroke(0.29,0,1.11,0,6,ink)
  stroke(0.29,0,1.11,0,3,brass)
  stroke(0.32,0,0.48,0,8,ink)
  stroke(0.34,-0.06,0.46,-0.06,2,steel)
  stroke(0.04,-0.07,0.26,-0.07,1,brass)
  if kind == "mine" then
    for _, s in ipairs({-1,1}) do
      stroke(1.10,0,1.05,s*0.23,6,ink)
      stroke(1.06,s*0.20,0.97,s*0.34,4,ink)
      stroke(0.98,s*0.33,0.87,s*0.43,2,ink)
      stroke(1.10,0,1.05,s*0.23,4,steel)
      stroke(1.06,s*0.21,0.97,s*0.34,2,steel)
      stroke(1.15,0,1.10,s*0.22,1.5,edge)
      stroke(1.10,s*0.22,0.90,s*0.42,1,edge)
    end
  elseif kind == "chop" then
    stroke(1.02,-0.14,1.02,0.30,10,ink)
    stroke(1.02,-0.10,1.02,0.28,7,steel)
    stroke(1.02,0.12,1.02,0.34,15,ink)
    stroke(1.02,0.12,1.02,0.30,12,steel)
    stroke(0.82,0.29,1.22,0.29,3,edge)
  else
    stroke(1,-0.26,1,0.30,11,ink)
    stroke(1,-0.22,1,0.26,8,steel)
    stroke(0.86,0.23,1.14,0.23,2,edge)
    stroke(1.09,-0.19,1.09,0.18,2,edge)
    stroke(0.90,-0.18,0.90,0.18,2,ink)
    stroke(1,-0.09,1,0.09,4,leather)
  end
  if t >= 0 and t < 5 then
    local r = 1.25 + t * 0.045
    for i = -1,1 do stroke(r,i*0.18,r+0.17,i*0.32,3,brass) end
  end
end

local function human(player)
  if player and player.connected and player.controller_type == defines.controllers.character
      and Owner.matches(player) and not player.vehicle then
    return player.character
  end
end

function Actions.built(event)
  local e = event.entity
  if not e or not e.valid or e.type == "entity-ghost" or e.type == "tile-ghost" then return end
  local body = human(game.get_player(event.player_index))
  if not body or body.surface ~= e.surface then return end
  local old = storage.owner_action
  if old and old.body == body and old.kind == "build" and event.tick - old.start < 22 then return end
  storage.owner_action = {body = body, kind = "build", target = e.position, start = event.tick}
end

function Actions.tick(event)
  local action = storage.owner_action
  for _, player in pairs(game.connected_players) do
    local body = human(player)
    if body then
      local target = player.selected
      if player.mining_state.mining and player.character_mining_progress > 0
          and target and target.valid and target.surface == body.surface then
        -- Base character uses 26 frames at 0.9 frames/tick, striking on
        -- frame 19. Keep cadence through repeated strikes on one patch.
        if not action or action.body ~= body or action.entity ~= target then
          action = {body = body, entity = target, start = event.tick,
            kind = target.type == "tree" and "chop" or "mine"}
          storage.owner_action = action
        end
        local age = event.tick - action.start
        -- Compress the first stroke when a short task would end mid-windup.
        if age < 20 then age = math.max(age, math.min(20, player.character_mining_progress * 25)) end
        Actions.draw(body, target.position, action.kind, age % 29)
        return
      elseif action and action.body == body and action.kind == "build" and event.tick - action.start < 22 then
        Actions.draw(body, action.target, action.kind, event.tick - action.start)
        return
      end
    end
  end
  if action then storage.owner_action = nil end
end

function Actions.safe(callback)
  return function(event)
    if storage.actions_failed and event.tick - storage.actions_failed < 3600 then return end
    local ok, err = pcall(callback, event)
    if not ok then
      if not storage.actions_failed then log("crewmate actions: " .. tostring(err)) end
      storage.actions_failed = event.tick
    end
  end
end

return Actions
