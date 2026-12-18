-- Runtime stage. The crewmate is a plain character entity with no player
-- attached; everything it does is driven from outside over RCON, through the
-- remote interface in script/api.lua.
require("script.body")
require("script.senses")
require("script.hands")
require("script.conditions")
require("script.works")
require("script.craft")
require("script.personality")
local Plan = require("script.plan")
require("script.salvage")
require("script.stash")
require("script.autoresearch")
require("script.api")

local Camera = require("script.camera")
-- Camera, plan and lessons share the one allowed join registration.
local Lessons = require("script.lessons")
script.on_event(defines.events.on_player_joined_game, function(event)
  Camera.joined(event)
  if Plan.joined then Plan.joined(event) end
  Lessons.observe(event)
end)
