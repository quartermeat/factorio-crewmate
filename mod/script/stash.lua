-- One real container, remembered across saves, for handing materials between jobs.
local Body = require("script.body")
local Hands = require("script.hands")

local Stash = {}

local function designated()
  local state = storage.crew or {}
  local chest = state.shared_chest
  if not chest then return nil, "no shared chest has been placed" end
  if not chest.valid then return nil, "the shared chest was destroyed; place another" end
  if chest.type ~= "container" or not chest.get_inventory(defines.inventory.chest) then
    return nil, "the designated shared chest is no longer a container"
  end
  return chest
end

function Stash.chest()
  return designated()
end

function Stash.status()
  local chest, err = designated()
  if not chest then return nil, err end
  local contents = {}
  for _, stack in ipairs(chest.get_inventory(defines.inventory.chest).get_contents()) do
    contents[#contents + 1] = {name = stack.name, count = stack.count, quality = stack.quality}
  end
  table.sort(contents, function(a, b) return a.name < b.name end)
  return {position = chest.position, surface = chest.surface.name, name = chest.name, contents = contents}
end

-- helpers.table_to_json writes {} for an empty Lua table. Assemble this one
-- array explicitly so an empty chest still has contents: [].
function Stash.status_json()
  local status, err = Stash.status()
  if not status then return nil, err end
  local entries = {}
  for _, entry in ipairs(status.contents) do entries[#entries + 1] = helpers.table_to_json(entry) end
  status.contents = "__CREW_CONTENTS_ARRAY__"
  local encoded = helpers.table_to_json({ok = true, result = status})
  return (encoded:gsub('"__CREW_CONTENTS_ARRAY__"', function()
    return '[' .. table.concat(entries, ",") .. ']'
  end))
end

local function home(body, near)
  if type(near) == "table" and tonumber(near.x) and tonumber(near.y) then
    return {x = tonumber(near.x), y = tonumber(near.y)}
  end
  local state = storage.crew or {}
  if state.base and state.base.position then return state.base.position end
  local furnace = body.surface.find_entities_filtered{type = "furnace", force = body.force, limit = 1}[1]
  return furnace and furnace.position or body.position
end

-- Called by the plan runner. "make" is spliced by its existing handler.
function Stash.place(body, step)
  local chest = designated()
  if chest then return "done", chest end
  local item = Hands.carrying(body, "iron-chest") > 0 and "iron-chest" or "wooden-chest"
  if Hands.carrying(body, item) == 0 then return "make", item end
  local target = step.target or home(body, step.near)
  if not step.target then
    local spot, err = Hands.free_spot(body, item, defines.direction.north, target)
    if not spot then return nil, err end
    step.target = spot
    target = spot
  end
  if not Hands.within_reach(body, target) then
    Body.walk_to(target)
    return "walking"
  end
  Body.halt()
  local placed, err = Hands.place(body, {entity = item, x = target.x, y = target.y})
  if not placed then return nil, err end
  storage.crew.shared_chest = placed
  return "done", placed
end

local function access(body)
  local chest, err = designated()
  if not chest then return nil, err end
  if body.surface ~= chest.surface then return nil, "the shared chest is on another surface" end
  if not Hands.within_reach(body, chest.position) then
    Body.walk_to(chest.position)
    return nil, "walking"
  end
  Body.halt()
  return chest
end

function Stash.deposit(body, keep)
  local chest, err = access(body)
  if not chest then return nil, err end
  local source = body.get_main_inventory()
  local target = chest.get_inventory(defines.inventory.chest)
  if not source then return nil, "Crew has no inventory" end
  local reserved = {}
  if keep == nil then
    for _, fuel in ipairs({"coal", "solid-fuel", "wood", "rocket-fuel", "nuclear-fuel"}) do
      if source.get_item_count(fuel) > 0 then
        reserved[fuel] = math.min(source.get_item_count(fuel), prototypes.item[fuel].stack_size)
        break
      end
    end
  else
    if type(keep) ~= "table" then return nil, "keep must be a list" end
    for _, entry in ipairs(keep) do
      if type(entry) ~= "table" or type(entry.name) ~= "string" or not prototypes.item[entry.name]
        or type(entry.count) ~= "number" or entry.count < 0 or entry.count % 1 ~= 0 then
        return nil, "each keep entry needs an item name and nonnegative integer count"
      end
      reserved[entry.name] = (reserved[entry.name] or 0) + entry.count
    end
  end
  local moved = {}
  for _, stack in ipairs(source.get_contents()) do
    local keep_count = math.min(stack.count, reserved[stack.name] or 0)
    reserved[stack.name] = (reserved[stack.name] or 0) - keep_count
    local count = stack.count - keep_count
    if count > 0 then
      local inserted = target.insert{name = stack.name, count = count, quality = stack.quality}
      if inserted > 0 then
        source.remove{name = stack.name, count = inserted, quality = stack.quality}
        moved[#moved + 1] = {name = stack.name, count = inserted, quality = stack.quality}
      end
      if inserted < count then return nil, "the shared chest is full; some items remain in Crew's inventory" end
    end
  end
  return moved
end

function Stash.fetch(body, item, count)
  if type(item) ~= "string" or not prototypes.item[item] then return nil, "fetch needs a real item name" end
  if type(count) ~= "number" or count < 1 or count % 1 ~= 0 then return nil, "fetch needs a positive integer count" end
  local chest, err = access(body)
  if not chest then return nil, err end
  local source = chest.get_inventory(defines.inventory.chest)
  local held = source.get_item_count(item)
  local moved = body.get_main_inventory().insert{name = item, count = math.min(count, held)}
  if moved > 0 then source.remove{name = item, count = moved} end
  return moved
end

return Stash
