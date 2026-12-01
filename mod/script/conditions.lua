-- The small checks that let a directive, or a personality with an opinion, decide
-- what to do next without asking anyone. Every one is a question about the world
-- or the agent's own pockets, answerable on the spot.

local Hands = require("script.hands")
local Works = require("script.works")

-- Conditions: the small checks that let a directive decide what to do next
-- without asking anyone. Every one of them is a question about the world or the
-- agent's own pockets, answerable on the spot.
local Conditions = {}

local CONDITIONS = {}

CONDITIONS.carrying = function(plan, body, test)
  local item = test.item
  local count = Hands.carrying(body, item)
  if test.at_least then return count >= test.at_least, string.format("%d %s", count, item) end
  if test.less_than then return count < test.less_than, string.format("%d %s", count, item) end
  return count > 0, string.format("%d %s", count, item)
end

CONDITIONS.exists = function(plan, body, test)
  local found = body.surface.count_entities_filtered
  {
    name = test.entity,
    position = body.position,
    radius = test.within or 64,
    force = body.force,
  }
  if test.at_least then return found >= test.at_least, tostring(found) end
  -- The negative form, so a directive can say "build one unless there is one".
  if test.at_most then return found <= test.at_most, tostring(found) end
  return found > 0, tostring(found)
end

-- What the machines nearby are holding. "My pockets are empty" is not the same
-- question as "there is nothing left to smelt": with a furnace part way through
-- a batch, refilling pockets means walking to the ore patch and back while the
-- burn it already has would have finished on its own.
CONDITIONS.machine = function(plan, body, test)
  local total = 0
  for _, machine in ipairs(body.surface.find_entities_filtered
  {
    name = test.entity,
    position = body.position,
    radius = test.within or 32,
    force = body.force,
  }) do
    if test.item then total = total + machine.get_item_count(test.item) end
  end
  if test.at_least then return total >= test.at_least, tostring(total) end
  if test.at_most then return total <= test.at_most, tostring(total) end
  return total > 0, tostring(total)
end

CONDITIONS.resource_within = function(plan, body, test)
  local found = Works.find_resource(body, test.resource, test.within or 128)
  return found ~= nil, found and string.format("%.0f tiles", found.distance) or "none"
end

CONDITIONS.upkeep_issue = function(plan, body, test)
  return plan.upkeep_issue == test, tostring(plan.upkeep_issue)
end

function Conditions.hold(plan, body, condition)
  if not condition then return true end
  for name, test in pairs(condition) do
    local check = CONDITIONS[name]
    if not check then return false, "I do not know how to check " .. name end
    local ok_, detail = check(plan, body, test)
    if not ok_ then return false, detail end
  end
  return true
end


return Conditions
