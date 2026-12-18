package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A headless host has no players. Pass a player fixture to the observer in a
// private mod copy. Use actual Factorio surfaces, entities, recipes and files.
func TestIntegrationLessons(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	var output string
	game := hostTestFixture(t, `{"seed":20260912}`, func(source, work string) string {
		output = filepath.Join(work, "script-output", "crewmate")
		dir := filepath.Join(work, "fixture")
		if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "script", "lessons.lua")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		lua := strings.Replace(string(b), "return Lessons", `
remote.add_interface("test_lessons", {run = function()
  local surface = game.surfaces.nauvis
  Lessons.observe{name=events.on_blueprint_settings_pasted}
  local player = {name = "other", surface = surface, position = {x=0,y=0}}
  local e = surface.create_entity{name="assembling-machine-1", position={0,0}, force="player", direction=4}
  local function send(id)
    observe({name=id, entity=e, item_stack={name="transport-belt",count=2}, recipe={name="transport-belt"}}, player)
  end
  send(events.on_built_entity)
  player.name = "quartermeat"
  send(events.on_player_joined_game)
  send(events.on_player_crafted_item)
  send(events.on_player_crafted_item)
  send(events.on_built_entity)
  send(events.on_gui_opened)
  send(events.on_gui_closed)
  send(events.on_gui_opened)
  e.set_recipe("iron-gear-wheel")
  send(events.on_gui_closed)
  send(events.on_player_mined_entity)
end})
return Lessons`, 1)
		if err := os.WriteFile(file, []byte(lua), 0644); err != nil {
			t.Fatal(err)
		}
		return dir
	})
	reply, err := game.exec(`/sc local ok,err=pcall(remote.call,"test_lessons","run") rcon.print(ok and "ok" or tostring(err))`)
	if err != nil || strings.TrimSpace(reply) != "ok" {
		t.Fatalf("fixture %q %v", reply, err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(output, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	trace := read("lessons.jsonl")
	if strings.Count(trace, "\n") != 6 || strings.Contains(trace, "other") || !strings.Contains(trace, `"seed":20260912`) {
		t.Fatal(trace)
	}
	deadline := time.Now().Add(8 * time.Second)
	for !strings.Contains(read("build-plan.md"), "remove") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	plan := read("build-plan.md")
	rest := plan
	for _, want := range []string{"craft 4 × transport-belt", "build 1 × assembling-machine-1 facing", "first build", "configure", "iron-gear-wheel", "remove"} {
		var ok bool
		_, rest, ok = strings.Cut(rest, want)
		if !ok {
			t.Fatalf("missing %q in %s", want, plan)
		}
	}
}
