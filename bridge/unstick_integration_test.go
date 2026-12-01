package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// An enclosed body cannot reach any tile in this patch. The mine step must
// stop with a useful reason instead of refreshing its timeout for every tile.
func TestIntegrationMineStopsAtUnreachablePatch(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-32,-32},{32,32}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-32,32 do for y=-32,32 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`for x=-1,1 do for y=-1,1 do if math.abs(x)==1 or math.abs(y)==1 then ` +
		`assert(s.create_entity{name="stone-wall",position={x,y},force=f}) end end end ` +
		`for x=8,12 do assert(s.create_entity{name="stone",position={x+0.5,0.5},amount=1000}) end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	plan := map[string]any{"name": "unreachable-stone", "steps": []map[string]any{
		{"do": "mine", "resource": "stone", "item": "stone", "amount": 1, "radius": 32},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", nil)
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
			t.Fatalf("plan_status: %v: %s", err, raw)
		}
		if status.State == "failed" {
			if !strings.Contains(status.Error, "could not reach stone") {
				t.Fatalf("mine stopped for the wrong reason: %s", raw)
			}
			var skipped int
			for _, entry := range status.Log {
				if entry.Outcome == "skipped" {
					skipped++
				}
			}
			if skipped == 0 || skipped > 3 {
				t.Fatalf("mine tried %d blocked tiles: %s", skipped, raw)
			}
			return
		}
		if status.State == "done" {
			t.Fatalf("mined through the wall: %s", raw)
		}
		time.Sleep(200 * time.Millisecond)
	}
	raw, _ := game.Call("plan_status", nil)
	t.Fatalf("mine kept trying unreachable tiles: %s", raw)
}
