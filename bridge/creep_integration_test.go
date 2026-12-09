package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCreepIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":false}`)
	if _, err := game.Call("summon", map[string]any{}); err != nil {
		t.Fatalf("summon: %v", err)
	}
	setup := `/sc local s=game.surfaces.nauvis local c=s.find_entities_filtered{name="character"}[1] ` +
		`local p=s.find_non_colliding_position("biter-spawner",{c.position.x+40,c.position.y},16,0.5) ` +
		`if not p then error("no spawner position") end ` +
		`local n=s.create_entity{name="biter-spawner",position=p,force="enemy"} ` +
		`local inv=c.get_main_inventory() ` +
		`inv.insert{name="gun-turret",count=4} inv.insert{name="firearm-magazine",count=60} ` +
		`rcon.print(helpers.table_to_json{x=p.x,y=p.y,turrets=inv.get_item_count("gun-turret"),ammo=inv.get_item_count("firearm-magazine")})`
	reply, err := game.client.Exec(setup)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	var fixture struct {
		X, Y    float64
		Turrets int
		Ammo    int
	}
	if err := json.Unmarshal([]byte(reply), &fixture); err != nil {
		t.Fatalf("setup reply %q: %v", reply, err)
	}
	if fixture.Turrets < 4 || fixture.Ammo < 60 {
		t.Fatalf("bad creep fixture: %+v", fixture)
	}
	plan := map[string]any{"name": "creep-test", "steps": []map[string]any{{
		"do": "creep", "x": fixture.X, "y": fixture.Y,
		"radius": 12, "turrets": 4, "ammo": "firearm-magazine", "per_turret": 10,
		"timeout": 120,
	}}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatalf("run_plan: %v", err)
	}
	deadline := time.Now().Add(3 * time.Minute)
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
			t.Fatalf("creep failed: %s; status %s", status.Error, raw)
		}
		if status.State == "done" {
			if !strings.Contains(string(raw), `"cleared"`) {
				t.Fatalf("creep finished without a cleared record: %s", raw)
			}
			probe := `/sc local s=game.surfaces.nauvis local c=s.find_entities_filtered{name="character"}[1] ` +
				`local n=s.find_entities_filtered{type="unit-spawner",force="enemy",position={` +
				`x=` + strconv.FormatFloat(fixture.X, 'f', -1, 64) + `,y=` +
				strconv.FormatFloat(fixture.Y, 'f', -1, 64) + `},radius=12} ` +
				`rcon.print(helpers.table_to_json{nests=#n,turrets=c.get_main_inventory().get_item_count("gun-turret")})`
			reply, err := game.client.Exec(probe)
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ Nests, Turrets int }
			if err := json.Unmarshal([]byte(reply), &result); err != nil {
				t.Fatalf("probe reply %q: %v", reply, err)
			}
			if result.Nests != 0 || result.Turrets < 1 {
				t.Fatalf("creep did not clear and recover: %+v", result)
			}
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("creep plan did not finish")
}
