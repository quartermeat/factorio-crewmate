package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRepairIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	if _, err := game.Call("summon", map[string]any{}); err != nil {
		t.Fatalf("summon: %v", err)
	}

	// Test setup only: create a damaged friendly assembler and two pocket packs.
	// The first pack is nearly spent so finishing the repair reduces pack count.
	setup := `/sc local s=game.surfaces.nauvis local c=s.find_entities_filtered{name="character"}[1] ` +
		`local p=s.find_non_colliding_position("assembling-machine-1",{c.position.x+5,c.position.y},16,0.5) ` +
		`local a=s.create_entity{name="assembling-machine-1",position=p,force=c.force} ` +
		`a.health=a.max_health-100 local inv=c.get_main_inventory() inv.insert{name="repair-pack",count=2} ` +
		`local pack=inv.find_item_stack("repair-pack") pack.durability=25 ` +
		`rcon.print(helpers.table_to_json{x=p.x,y=p.y,max=a.max_health,before=a.health,packs=inv.get_item_count("repair-pack")})`
	reply, err := game.client.Exec(setup)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	var fixture struct {
		X, Y, Max, Before float64
		Packs             int
	}
	if err := json.Unmarshal([]byte(reply), &fixture); err != nil {
		t.Fatalf("setup reply %q: %v", reply, err)
	}
	if fixture.Packs != 2 || fixture.Before >= fixture.Max {
		t.Fatalf("bad repair fixture: %+v", fixture)
	}

	plan := map[string]any{"name": "repair-test", "steps": []map[string]any{{
		"do": "repair", "x": fixture.X, "y": fixture.Y, "name": "assembling-machine-1",
	}}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatalf("run_plan: %v", err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	done := false
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		var status struct{ State, Error string }
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.State == "failed" {
			t.Fatalf("repair failed: %s", status.Error)
		}
		if status.State == "done" {
			if !strings.Contains(string(raw), `"repaired"`) {
				t.Fatalf("repair finished without a progress record: %s", raw)
			}
			done = true
			break
		}
		time.Sleep(time.Second)
	}
	if !done {
		t.Fatal("repair plan did not finish")
	}
	probe := `/sc local s=game.surfaces.nauvis local c=s.find_entities_filtered{name="character"}[1] ` +
		`local a=s.find_entities_filtered{name="assembling-machine-1",position={` +
		`x=` + strconv.FormatFloat(fixture.X, 'f', -1, 64) + `,y=` + strconv.FormatFloat(fixture.Y, 'f', -1, 64) + `},radius=1}[1] ` +
		`rcon.print(helpers.table_to_json{health=a.health,max=a.max_health,packs=c.get_main_inventory().get_item_count("repair-pack")})`
	reply, err = game.client.Exec(probe)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Health, Max float64
		Packs       int
	}
	if err := json.Unmarshal([]byte(reply), &result); err != nil {
		t.Fatalf("probe reply %q: %v", reply, err)
	}
	if result.Health != result.Max || result.Packs >= fixture.Packs {
		t.Fatalf("repair did not heal and consume a pack: %+v; before %+v", result, fixture)
	}
}
