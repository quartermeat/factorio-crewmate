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
require("script.plan")
require("script.salvage")
require("script.stash")
require("script.camera")
require("script.autoresearch")
require("script.api")
