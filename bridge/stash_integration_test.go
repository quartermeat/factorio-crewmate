package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func waitStashPlan(t *testing.T, game *Game) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var state struct{ State, Error string }
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatalf("plan status: %s: %v", raw, err)
		}
		if state.State == "done" {
			return
		}
		if state.State != "running" {
			t.Fatalf("plan stopped: %s", raw)
		}
		time.Sleep(200 * time.Millisecond)
	}
	raw, _ := game.Call("plan_status", nil)
	t.Fatalf("plan timed out: %s", raw)
}

func TestIntegrationStashHandoff(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local s=game.surfaces.nauvis ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-20,-20},{20,20}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-20,20 do for y=-20,20 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`s.create_entity{name="stone",position={3,8},amount=10000} ` +
		`s.create_entity{name="coal",position={6,8},amount=10000} ` +
		`s.create_entity{name="tree-01",position={9,8}} ` +
		`local b=s.find_entities_filtered{name="character"}[1] b.get_main_inventory().clear() rcon.print("ready")`
	reply, err := game.client.Exec(setup)
	if err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %s: %v", reply, err)
	}
	_, err = game.Call("run_plan", map[string]any{"name": "mine for stash", "steps": []map[string]any{
		{"do": "mine", "resource": "stone", "item": "stone", "amount": 5, "radius": 32},
		{"do": "mine", "resource": "coal", "item": "coal", "amount": 4, "radius": 32},
	}})
	if err != nil {
		t.Fatal(err)
	}
	waitStashPlan(t, game)
	if _, err := game.Call("shared_chest_place", nil); err != nil {
		t.Fatal(err)
	}
	waitStashPlan(t, game)
	raw, err := game.Call("shared_chest_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	var chest struct {
		Position struct{ X, Y float64 }
		Surface  string
		Contents []struct {
			Name  string
			Count int
		}
	}
	if err := json.Unmarshal(raw, &chest); err != nil {
		t.Fatalf("chest status: %s: %v", raw, err)
	}
	if chest.Surface != "nauvis" || chest.Contents == nil || len(chest.Contents) != 0 {
		t.Fatalf("new chest: %s", raw)
	}
	if _, err := game.Call("stash", map[string]any{"keep": []map[string]any{{"name": "coal", "count": 2}}}); err != nil {
		t.Fatal(err)
	}
	waitStashPlan(t, game)
	raw, err = game.Call("shared_chest_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &chest); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, entry := range chest.Contents {
		counts[entry.Name] += entry.Count
	}
	if counts["stone"] != 5 || counts["coal"] != 2 {
		t.Fatalf("chest inventory: %s", raw)
	}
	carried, err := game.Call("carrying", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(carried), `"stone"`) {
		t.Fatalf("Crew kept stone: %s", carried)
	}
	if _, err := game.Call("fetch", map[string]any{"item": "stone", "count": 3}); err != nil {
		t.Fatal(err)
	}
	waitStashPlan(t, game)
	raw, err = game.Call("shared_chest_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &chest); err != nil {
		t.Fatal(err)
	}
	counts = map[string]int{}
	for _, entry := range chest.Contents {
		counts[entry.Name] += entry.Count
	}
	if counts["stone"] != 2 || counts["coal"] != 2 {
		t.Fatalf("after fetch: %s", raw)
	}
	carried, err = game.Call("carrying", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(carried), `"stone"`) {
		t.Fatalf("Crew did not fetch stone: %s", carried)
	}
}
