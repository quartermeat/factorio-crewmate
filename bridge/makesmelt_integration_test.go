package main

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// No plates or furnaces are supplied. The only fixture change is unlocking the
// belt recipe; Crew must mine, build an oven, smelt, and handcraft on its own.
func TestMakeSmeltBeltsFromOre(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc game.forces.player.technologies["logistics"].researched=true game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %v %q", err, reply)
	}
	carried, err := game.Call("carrying", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(carried), "iron-plate") || strings.Contains(string(carried), "transport-belt") {
		t.Fatalf("expected an empty start: %s", carried)
	}
	plan := map[string]any{"name": "make-smelt-belts", "steps": []map[string]any{
		{"do": "make", "item": "transport-belt", "count": 100, "radius": 512},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Minute)
	var raw json.RawMessage
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		raw, err = game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			State string `json:"state"`
			Error string `json:"error"`
			Log   []struct {
				Outcome string `json:"outcome"`
			} `json:"log"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.State == "failed" {
			t.Fatalf("make stopped: %s", raw)
		}
		if status.State != "done" {
			continue
		}
		var smelted bool
		for _, entry := range status.Log {
			if entry.Outcome == "smelting" {
				smelted = true
			}
		}
		if !smelted {
			t.Fatalf("make finished without a smelting splice: %s", raw)
		}
		carried, err = game.Call("carrying", nil)
		if err != nil {
			t.Fatal(err)
		}
		var pocket struct {
			Carrying []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"carrying"`
		}
		if err := json.Unmarshal(carried, &pocket); err != nil {
			t.Fatal(err)
		}
		for _, stack := range pocket.Carrying {
			if stack.Name == "transport-belt" && stack.Count >= 100 {
				return
			}
		}
		t.Fatalf("completed without 100 belts: %s", carried)
	}
	t.Fatalf("make exceeded 20 minutes: %s", raw)
}

// A direct craft step pauses with its own target set. The nested furnace craft
// must use a fresh target, then the original belt target must resume unchanged.
func TestMakeSmeltCraftTargetSurvivesNestedFurnace(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc game.forces.player.technologies["logistics"].researched=true game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %v %q", err, reply)
	}
	plan := map[string]any{"name": "craft-with-smelt", "steps": []map[string]any{
		{"do": "craft", "item": "transport-belt", "count": 2, "radius": 512},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		raw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.State == "failed" {
			t.Fatalf("nested craft failed: %s", raw)
		}
		if status.State != "done" {
			continue
		}
		carried, err := game.Call("carrying", nil)
		if err != nil {
			t.Fatal(err)
		}
		var pocket struct {
			Carrying []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"carrying"`
		}
		if err := json.Unmarshal(carried, &pocket); err != nil {
			t.Fatal(err)
		}
		var belts, spareFurnaces int
		for _, stack := range pocket.Carrying {
			switch stack.Name {
			case "transport-belt":
				belts = stack.Count
			case "stone-furnace":
				spareFurnaces = stack.Count
			}
		}
		if belts < 2 || spareFurnaces != 0 {
			t.Fatalf("craft target leaked into furnace craft: belts=%d spare furnaces=%d; status=%s", belts, spareFurnaces, raw)
		}
		return
	}
	t.Fatal("nested craft exceeded five minutes")
}

// Change terrain after the pathfinder has returned a route. Crew walks to the
// new shore, where its saved waypoint points into water, then has to re-path.
func TestMakeSmeltPinnedBodyRepaths(t *testing.T) {
	// Open (v0.32.0): this shore fixture does not reproduce the live pin
	// (body at -28.5,17.5 walking south into water for minutes); host runs
	// fail on the fixture's own route check. Re-enable with a faithful fixture.
	if os.Getenv("CREWMATE_PINNED_FIXTURE") == "" {
		t.Skip("set CREWMATE_PINNED_FIXTURE=1; fixture does not yet reproduce the live pin")
	}
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local s=game.surfaces.nauvis ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-24,-24},{24,24}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-24,24 do for y=-24,24 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end ` +
		`s.set_tiles(tiles) game.speed=1 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("terrain setup: %v %q", err, reply)
	}
	plan := map[string]any{"name": "shore-detour", "steps": []map[string]any{
		{"do": "goto", "x": 16.5, "y": 0.5, "within": 1},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	pathDeadline := time.Now().Add(20 * time.Second)
	var gotPath bool
	for time.Now().Before(pathDeadline) {
		raw, err := game.Call("status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			Body struct {
				Position struct{ X, Y float64 }  `json:"position"`
				Path     struct{ Waypoints int } `json:"path"`
			} `json:"body"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.Body.Path.Waypoints > 0 && status.Body.Position.X < 3 {
			gotPath = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !gotPath {
		t.Fatal("path was not established before the body reached the shore")
	}
	water := `/sc local s=game.surfaces.nauvis local tiles={} ` +
		`for x=4,10 do for y=-6,6 do tiles[#tiles+1]={name="water",position={x,y}} end end ` +
		`s.set_tiles(tiles) game.speed=10 rcon.print("shore ready")`
	if reply, err := game.client.Exec(water); err != nil || !strings.Contains(reply, "shore ready") {
		t.Fatalf("shore setup: %v %q", err, reply)
	}
	deadline := time.Now().Add(2 * time.Minute)
	var raw json.RawMessage
	var err error
	var reachedShore bool
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		raw, err = game.Call("status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			Body struct {
				Position struct{ X, Y float64 } `json:"position"`
			} `json:"body"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if status.Body.Position.X > 2.5 && status.Body.Position.X < 4.5 {
			reachedShore = true
		}
		planRaw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var planStatus struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(planRaw, &planStatus); err != nil {
			t.Fatal(err)
		}
		if planStatus.State == "failed" {
			t.Fatalf("route failed at the shore: %s; body=%s", planRaw, raw)
		}
		if planStatus.State == "done" {
			if !reachedShore || math.Abs(status.Body.Position.X-16.5) > 1.5 {
				t.Fatalf("route did not traverse the shore: %s; body=%s", planRaw, raw)
			}
			return
		}
	}
	t.Fatalf("body stayed pinned: %s", raw)
}
