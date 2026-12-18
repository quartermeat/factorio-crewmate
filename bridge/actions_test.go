package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Supply only player reads in the private host. Factorio runs the real tick
// callback, owns the character and targets, and ages the render objects.
func TestIntegrationActions(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostTestFixture(t, `{"seed":1816403792}`, func(source, work string) string {
		dir := filepath.Join(work, "fixture")
		if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"owner", "actions"} {
			file := filepath.Join(dir, "script", name+".lua")
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			lua := strings.ReplaceAll(string(src), "game.", "Owner.fixture.")
			if name == "actions" {
				lua = strings.Replace(lua, "return Actions", `
local state, player = {}, {}
setmetatable(player,{__index=state,__newindex=function() error("player mutated") end})
Owner.fixture = {connected_players={}, get_player=function(i) if i==1 then return player end end}
local function lines()
  local result = {}
  for _, obj in pairs(rendering.get_all_objects("crewmate")) do
    if obj.type == "line" then
      assert(obj.from.entity == state.character)
      result[#result+1] = obj
    end
  end
  return result
end
local tick, samples = Actions.tick, {}
function Actions.tick(event)
  tick(event)
  local objects=lines()
  if #objects>0 and storage.owner_action then
    local k=storage.owner_action.kind
    local o=objects[1].to.offset
    samples[k]=samples[k] or {x=o[1],y=o[2]}
    local first=samples[k]
    if first.x~=o[1] or first.y~=o[2] then first.moved=true end
  end
end
remote.add_interface("test_actions",{run=function(cmd)
  if cmd == "start" then
    local s=game.surfaces.nauvis
    Owner.fixture.surfaces=game.surfaces
    Owner.fixture.connected_players={player}
    state.name,state.index,state.connected,state.controller_type="",1,true,defines.controllers.character
    state.character=assert(s.create_entity{name="character",position={0,0},force="player"})
    state.selected=assert(s.create_entity{name="iron-ore",position={2,0},amount=100})
    state.mining_state={mining=true}
    state.character_mining_progress=0
    return "idle"
  end
  if cmd == "check" then
    assert(not storage.actions_failed)
    for _,kind in ipairs({"mine","chop","build"}) do assert(samples[kind] and samples[kind].moved, kind) end
  end
  if cmd == "mine" then state.character_mining_progress=0.35 end
  if cmd == "chop" then state.selected=assert(game.surfaces.nauvis.create_entity{name="tree-01",position={-3,0}}) end
  if cmd == "stop" then state.mining_state.mining=false end
  if cmd == "build" then
    local e=assert(game.surfaces.nauvis.create_entity{name="wooden-chest",position={3,1},force="player"})
    Actions.built{entity=e,player_index=1,tick=game.tick}
    local action=assert(storage.owner_action)
    Actions.built{entity=e,player_index=1,tick=game.tick+1}
    assert(action==storage.owner_action)
  end
  local objects=lines()
  if #objects==0 then return "idle" end
  local o=objects[1].to.offset
  return storage.owner_action.kind.." "..o[1].." "..o[2]
end})
return Actions`, 1)
			}
			if err := os.WriteFile(file, []byte(lua), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	})
	run := func(cmd string) string {
		t.Helper()
		reply, err := game.exec(`/sc local ok,r=pcall(remote.call,"test_actions","run","` + cmd + `") rcon.print(tostring(r))`)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(reply)
	}
	expect := func(want string) string {
		t.Helper()
		time.Sleep(80 * time.Millisecond)
		got := run("read")
		if !strings.HasPrefix(got, want) {
			t.Fatalf("want %s got %q", want, got)
		}
		return got
	}
	if got := run("start"); got != "idle" {
		t.Fatal(got)
	}
	expect("idle")
	for _, kind := range []string{"mine", "chop", "build"} {
		if kind == "build" {
			run("stop")
			expect("idle")
		}
		run(kind)
		if kind != "build" {
			expect(kind + " ")
		}
	}
	time.Sleep(400 * time.Millisecond)
	if got := run("check"); got != "idle" {
		t.Fatal(got)
	}
	expect("idle")
}
