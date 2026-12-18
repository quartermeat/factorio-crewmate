package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIntegrationWorkChat(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	var path string
	game := hostTestFixture(t, `{"seed":1816403792}`, func(source, work string) string {
		path = filepath.Join(work, "script-output", "crewmate", "events.jsonl")
		// A headless host has no players. Stub only the joining player.
		dir := filepath.Join(work, "fixture")
		if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "script", "plan.lua")
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		lua := strings.Replace(string(src), "game.get_player(event.player_index)", "event.player", 1)
		lua = strings.Replace(lua, "return Plan\n", `
remote.add_interface("test_workchat", {join = function()
  local lines = {}
  Plan.joined{player={name="fixture",print=function(line) lines[#lines+1] = line end}}
  return table.concat(lines," ")
end})
return Plan
`, 1)
		if err := os.WriteFile(file, []byte(lua), 0644); err != nil {
			t.Fatal(err)
		}
		return dir
	})
	bodies := []string{"crew", "mate", "guard"}
	for _, body := range bodies {
		if _, err := game.Call("summon", map[string]any{"body": body}); err != nil {
			t.Fatal(err)
		}
		if _, err := game.Call("run_plan", map[string]any{"body": body, "name": "test", "automatic": true, "steps": []map[string]any{
			{"do": "wait", "ticks": 180}, {"do": "say", "message": "checking supplies"}, {"do": "say", "message": "checking supplies"},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	reply, err := game.exec(`/sc rcon.print(remote.call("test_workchat","join"))`)
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"[Crew]", "[Mate]", "[Guard]"} {
		if strings.Count(reply, label+"[/color] test 1/3 · wait 180 ticks") != 1 {
			t.Fatalf("join recap: %s", reply)
		}
	}
	deadline := time.Now().Add(12 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]map[string]int{}
		for _, body := range bodies {
			counts[body] = map[string]int{}
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var event struct {
				Body, Kind, Message string
				Shown               bool
			}
			if err := json.Unmarshal([]byte(line), &event); err != nil {
				t.Fatal(err)
			}
			if event.Shown {
				counts[event.Body][event.Message]++
			}
		}
		done := true
		for _, body := range bodies {
			seen := counts[body]
			if seen["test 1/3 · wait 180 ticks"] > 1 {
				t.Fatalf("unexpected chat %v", counts)
			}
			if seen["checking supplies"] != 1 || seen["goal: test -- 3 steps."] != 1 || seen["test 1/3 · wait 180 ticks"] != 1 || seen["test: done."] != 1 {
				done = false
			}
		}
		if done {
			t.Log(counts)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing chat %v", counts)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
