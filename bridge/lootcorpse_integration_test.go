package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// A dead body's pockets go to a force-neutral corpse; loot_corpse brings them back.
func TestLootCorpseIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	if _, err := game.Call("summon", map[string]any{}); err != nil {
		t.Fatalf("summon: %v", err)
	}
	// Test setup only: stock the body, then kill it so a corpse holds the plates.
	setup := `/sc local c=game.surfaces.nauvis.find_entities_filtered{type="character"}[1] ` +
		`c.insert{name="iron-plate",count=37} c.die() rcon.print("dead")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "dead") {
		t.Fatalf("setup: %q %v", reply, err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if _, err := game.Call("summon", map[string]any{}); err == nil {
			raw, _ := game.Call("status", map[string]any{})
			if !strings.Contains(string(raw), `"missing": true`) && !strings.Contains(string(raw), `"missing":true`) {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("body never came back")
		}
		time.Sleep(2 * time.Second)
	}
	plan := map[string]any{"name": "loot", "steps": []map[string]any{{"do": "loot_corpse", "radius": 200}}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatalf("run_plan: %v", err)
	}
	deadline = time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		var status struct{ State, Error string }
		_ = json.Unmarshal(raw, &status)
		if status.State == "failed" {
			t.Fatalf("loot failed: %s", status.Error)
		}
		if status.State == "done" {
			if !strings.Contains(string(raw), "looted") {
				t.Fatalf("plan finished without looting: %s", raw)
			}
			break
		}
		time.Sleep(time.Second)
	}
	raw, err := game.Call("carrying", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var carried struct {
		Carrying []struct {
			Name  string
			Count int
		}
	}
	_ = json.Unmarshal(raw, &carried)
	for _, item := range carried.Carrying {
		if item.Name == "iron-plate" && item.Count >= 37 {
			return
		}
	}
	t.Fatalf("plates not recovered: %s", raw)
}
