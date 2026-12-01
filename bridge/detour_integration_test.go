package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Ore behind a long wall: Crew must walk around it, which first takes it
// further from the ore in a straight line. That detour is progress, not a stall.
func TestIntegrationMineWalksAroundAWall(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	// TEST SETUP in a throwaway world: flat ground, a 41-tile wall at x=4
	// spanning y=-20..20, and stone just behind it.
	setup := `/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-48,-48},{48,48}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-48,48 do for y=-48,48 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`for y=-20,20 do assert(s.create_entity{name="stone-wall",position={4.5,y+0.5},force=f}) end ` +
		`for y=-1,1 do assert(s.create_entity{name="stone",position={7.5,y+0.5},amount=1000}) end ` +
		`game.speed=10 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	plan := map[string]any{"name": "detour-stone", "steps": []map[string]any{
		{"do": "mine", "resource": "stone", "item": "stone", "amount": 3, "radius": 32},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	var raw json.RawMessage
	for time.Now().Before(deadline) {
		var err error
		raw, err = game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		if st, e := game.Call("status", nil); e == nil {
			var b struct {
				Tick int `json:"tick"`
				Body struct {
					Position map[string]float64 `json:"position"`
					Doing    string             `json:"doing"`
					Path     map[string]any     `json:"path"`
				} `json:"body"`
			}
			_ = json.Unmarshal(st, &b)
			t.Logf("tick %d pos %.1f,%.1f %s path=%v", b.Tick, b.Body.Position["x"], b.Body.Position["y"], b.Body.Doing, b.Body.Path)
		}
		var status struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		switch status.State {
		case "done":
			return
		case "failed", "blocked":
			t.Fatalf("mine gave up instead of walking around: %s", raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("mine did not finish: %s", raw)
}
