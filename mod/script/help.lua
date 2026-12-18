-- One catalogue drives the player menu, topic lookup and console reference.
local Help = {}
local groups = {
  {"Getting started", {
    {"help", "/crew help [topic]", "Browse this guide. Select a topic below or name it in the command. Add text before the topic for console output.", "/crew help text build"},
    {"crew", "/crew", "List Crew's available personality classes. /agent accepts the same commands.", "/crew"},
    {"come", "/crew come [primary] [secondary]", "Summon Crew beside you and follow. Optional classes set Crew's personality.", "/crew come"},
    {"status", "/crew status", "Inspect Crew's location, activity and job. The where alias gives the same report.", "/crew where"},
    {"stop", "/crew stop", "Stop Crew's current job and wait for direction.", "/crew stop"},
  }},
  {"Jobs and inventory", {
    {"research", "/crew research", "Have Crew supply science packs for the queued research.", "/crew research"},
    {"build", "/crew build <item> [count]", "Gather materials, craft the item and place it near you. Omit the item to browse builds.", "/crew build stone-furnace 1"},
    {"do", "/crew do [directive]", "Browse available directives or run one by name. Use /crew do build -bp for blueprint choices.", "/crew do mine-coal"},
    {"mine", "/crew mine <ore> [count]", "Send Crew to hand-mine the named resource.", "/crew mine iron-ore 8"},
    {"make", "/crew make [item] [count]", "Browse craftable items or ask Crew to make the specified quantity.", "/crew make stone-furnace 1"},
    {"take", "/crew take <item> [count]", "Move items from your pockets into Crew's. Omitting count offers all the items of that type you carry.", "/crew take coal 8"},
    {"give", "/crew give [item]", "Return the named item from Crew to you. Omitting item returns everything that fits.", "/crew give coal"},
  }},
  {"Crew settings", {
    {"personality", "/crew personality [primary] [secondary]", "Inspect Crew's classes or choose one or two. Use none for the secondary to clear it. The who alias also works.", "/crew personality sparks scout"},
    {"aim", "/crew aim", "Inspect the technology goal selected by Crew's class.", "/crew aim"},
    {"auto", "/crew auto [on|off]", "Show or change autonomous research and chores for Crew's class.", "/crew auto off"},
    {"pin", "/crew pin [off]", "Mark Crew on the map. Add off to remove the marker.", "/crew pin"},
  }},
  {"Talking to pilots", {
    {"chat", "<name>, <message>", "In managed Play, ordinary chat is visible to other players. Address one pilot by name for a private reply. Queued means received for delivery.", "Crew, how is iron production?"},
    {"guard", "Guard, <message>", "Ask the defense pilot about turrets, supplies or repairs.", "Guard, status"},
    {"mate", "Mate, <message>", "Ask the builder to inspect production or give a concrete delivery order.", "Mate, check iron production"},
    {"mate deliver", "Mate, deliver <count> <item> [to destination]", "Bring, fetch and mine accept the same form. Use 1–999 coal, stone, iron ore, copper ore, iron plates, copper plates or red packs. Destination can be (x,y) or chest, machine or lab plus its unit ID.", "Mate, deliver 20 iron plates to (24,20)"},
    {"bot status", "<name>, status", "Get live status for Crew, Mate, Guard or Brute. This works in ordinary managed Play chat.", "Crew, status"},
    {"brute status", "Brute, status", "Inspect the trial controller's state and trial count.", "Brute, status"},
    {"brute start", "Brute, start", "Start or resume Brute's independent trial search. Resume also works.", "Brute, start"},
    {"brute pause", "Brute, pause", "Pause Brute's trial loop. Stop also works.", "Brute, pause"},
    {"epm", "/epm <message>", "Speak privately to the coordinator linked to this campaign. Plain chat goes to the separate game assistant.", "/epm What should we automate next?"},
    {"work", "EPM, work <Factorio task>", "Request a background project job from managed Play. Its ticket tracks progress.", "EPM, work Check the iron supply logic"},
    {"ticket", "EPM, status [ticket]", "Check a background job. Supply its ticket to look up that job.", "EPM, status"},
  }},
  {"Playing and watching", {
    {"play", "Play", "In the tiled viewer, click Play to join your character in fullscreen.", "Play"},
    {"spectate", "Spectate", "Click Spectate in fullscreen or send the example as ordinary chat. Your world keeps running.", "EPM, exit game"},
    {"next", "Next", "Click Next to follow the next avatar. This also resumes following after you pan.", "Next"},
    {"camera", "WASD / mouse wheel", "Focus the tiled viewer. Hold WASD to pan and scroll to zoom. Alt-mode keeps recipe icons visible.", "WASD"},
    {"overview", "Production overview", "Ask the coordinator for a wide factory image. The screenshot command runs from the campaign CLI.", "/epm Show me the production overview"},
  }},
}
local aliases = {agent="crew", where="status", who="personality", brute="brute status",
  ["brute resume"]="brute start", ["brute stop"]="brute pause", ["epm status"]="ticket",
  ["epm work"]="work", ["exit game"]="spectate", ["epm exit game"]="spectate",
  ["mate fetch"]="mate deliver", ["mate mine"]="mate deliver", ["mate bring"]="mate deliver",
  ["mate status"]="bot status", ["guard status"]="bot status", ["crew status"]="bot status", wasd="camera", zoom="camera", wheel="camera", ["crew chat"]="chat", crewmate="help"}
local root = "crewmate_help_frame"
local function names(rows)
  local out = {}
  for i, row in ipairs(rows) do out[i] = row[1] end
  return out
end

local function show(player, group, index)
  local frame = player.gui.screen[root]
  if not frame then
    frame = player.gui.screen.add{type="frame", name=root, direction="vertical", caption="Crewmate field guide"}
    frame.auto_center = true
  else frame.clear() end
  frame.tags = {group=group}
  frame.add{type="drop-down", name="section", items=names(groups), selected_index=group}
  local rows = groups[group][2]
  local entries = {}
  for i,row in ipairs(rows) do entries[i] = row[2] end
  frame.add{type="drop-down", name="topic", items=entries, selected_index=index}
  local row = rows[index]
  local label = frame.add{type="label", caption=row[3]}
  label.style.single_line = false
  label.style.width = math.max(200, math.min(440, player.display_resolution.width / player.display_scale - 60))
  frame.add{type="label", caption="Example"}
  local example = frame.add{type="textfield", text=row[4]}
  example.read_only = true
  example.style.horizontally_stretchable = true
  frame.add{type="button", name="dismiss", caption="Close"}
  player.opened = frame
end

function Help.open(player, query)
  query = (query or ""):lower():match("^%s*(.-)%s*$")
  local text = query == "text" or query:match("^text%s")
  if text then query = query:sub(5):match("^%s*(.-)%s*$") end
  if query:match("^crew,") then query = query:gsub("^crew,%s*", "crew ")
  else query = query:gsub("^/",""):gsub("^crew%s+", ""):gsub("^agent%s+", "") end
  query = query:gsub(",%s*"," ")
  query = aliases[query] or query
  local function print_line(line)
    if player then player.print(line) else rcon.print(line) end
  end
  if query == "" and (text or not player) then
    for _,g in ipairs(groups) do print_line(g[1] .. " — " .. table.concat(names(g[2]), ", ")) end
    print_line("Details: /crew help text <topic>")
    return
  end
  for gi,g in ipairs(groups) do
    for i,row in ipairs(g[2]) do
      if row[1] == query or (i == 1 and query == g[1]:lower()) or (gi == 1 and i == 1 and query == "") then
        if player and not text then show(player,gi,i) else
          print_line(row[2]); print_line(row[3]); print_line("Example: " .. row[4])
        end
        return
      end
    end
  end
  print_line("Unknown Crewmate topic. Use /crew help text for the topic list.")
end

script.on_event(defines.events.on_gui_selection_state_changed, function(e)
  local p = game.get_player(e.player_index)
  local frame = p.gui.screen[root]
  if not frame or not e.element.valid or e.element.parent ~= frame then return end
  if e.element.name == "section" then show(p,e.element.selected_index,1)
  elseif e.element.name == "topic" then show(p,frame.tags.group,e.element.selected_index) end
end)
script.on_event(defines.events.on_gui_click, function(e)
  local frame = game.get_player(e.player_index).gui.screen[root]
  if frame and e.element.valid and e.element.parent == frame and e.element.name == "dismiss" then frame.destroy() end
end)
function Help.closed(e)
  if e.element and e.element.valid and e.element.name == root then e.element.destroy() end
end
return Help
