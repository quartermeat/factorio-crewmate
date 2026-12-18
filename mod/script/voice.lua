-- Full event history outside the save; report work as it changes.
local Voice = {}
local BodyName = {crew = "Crew", mate = "Mate", guard = "Guard", brute = "Brute"}
local active_body = "crew"
function Voice.context(name) active_body = name end
local HISTORY_LIMIT = 64

local SHOWN = {reply = true, milestone = true, life = true, error = true,
  goal = true, stuck = true, progress = true, work = true}

-- Kinds that state a standing condition rather than report an event: saying one
-- twice in a row tells you nothing the first did not. They are held back until
-- the condition changes or the gap elapses.
local DEDUPED = {work = true, progress = true, error = true, stuck = true, goal = true}
local REPEAT_GAP = {work = 60 * 10, progress = 60 * 10, error = 60 * 60, stuck = 60 * 30, goal = 60 * 60 * 10}
local DEFAULT_GAP = 60 * 60

local function state()
  storage.crew = storage.crew or {}
  storage.crew.voice = storage.crew.voice or {last = {}, order = {}}
  return storage.crew.voice
end

-- The log runs from the tick handler, so it must never be able to break the
-- thing it is logging. Everything is protected, not just the write: reading the
-- seed assumes a surface that may be gone, and table_to_json throws on any
-- value a caller put in `detail` that cannot be serialised. Either one escaping
-- would stop the plan runner mid-directive, which is the opposite of what an
-- event log is for.
function Voice.record(kind, message, detail, shown)
  local success, err = pcall(function()
    local surface = game.surfaces.nauvis
    local record = {tick = game.tick, kind = kind, message = message,
      body = active_body,
      detail = detail, shown = shown == true,
      seed = surface and surface.map_gen_settings.seed or nil}
    helpers.write_file("crewmate/events.jsonl",
      helpers.table_to_json(record) .. "\n", true, 0)
  end)
  if not success then log("crewmate event log: " .. tostring(err)) end
end

-- Work descriptions can contain caller-supplied names. Keep them on one
-- line and prevent Factorio rich text from impersonating another speaker.
function Voice.line(message)
  local text = tostring(message):gsub("[%c%[%]]", " ")
  if #text > 220 then
    text = text:sub(1, 220):gsub("[\192-\255][\128-\191]*$", "") .. "..."
  end
  return "[color=0.85,0.55,0.30][" .. BodyName[active_body] .. "][/color] " .. text
end

function Voice.say(message, kind, key)
  kind = kind or "reply"
  local shown = SHOWN[kind] == true
  if shown and DEDUPED[kind] then
    local s = state()
    key = key or (kind .. ":" .. tostring(message))
    local gap = REPEAT_GAP[kind] or DEFAULT_GAP
    local previous = s.last[key]
    if previous and game.tick >= previous and game.tick - previous < gap then
      shown = false
    else
      if not previous then s.order[#s.order + 1] = key end
      s.last[key] = game.tick
      while #s.order > HISTORY_LIMIT do s.last[table.remove(s.order, 1)] = nil end
    end
  end
  Voice.record(kind, message, nil, shown)
  if shown then game.print(Voice.line(message)) end
  return shown
end

-- End an episode deliberately, so the next genuine occurrence is announced
-- instead of being mistaken for a repeat of the last one: the body got past
-- what was blocking it, the directive finished and may be run again.
function Voice.forget(key)
  local s = state()
  if s.last[key] == nil then return end
  s.last[key] = nil
  for index, existing in ipairs(s.order) do
    if existing == key then
      table.remove(s.order, index)
      break
    end
  end
end

function Voice.reply(player, message)
  Voice.record("reply", message, {player = player.name}, true)
  player.print(message)
end

return Voice
