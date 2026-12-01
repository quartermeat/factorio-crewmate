package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// An unpowered lab 20 tiles from the powered network gets a pole line.
func TestIntegrationPowerLinkConnectsALab(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	// TEST SETUP in a throwaway world only: flat ground, a power source with a
	// pole, a lab 20 tiles away, and materials in Crew's pockets.
	setup := `/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-40,-40},{40,40}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-40,40 do for y=-40,40 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`local src=s.create_entity{name="electric-energy-interface",position={-10,0},force=f} src.power_production=1000000 src.electric_buffer_size=1000000 ` +
		`s.create_entity{name="small-electric-pole",position={-8.5,0.5},force=f} ` +
		`s.create_entity{name="lab",position={12.5,0.5},force=f} ` +
		`for _,c in pairs(s.find_entities_filtered{type="character"}) do if not c.player then c.insert{name="wood",count=10} c.insert{name="copper-plate",count=20} end end ` +
		`f.technologies["electronics"].researched=true game.speed=10 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	plan := map[string]any{"name": "power-link-test", "steps": []map[string]any{
		{"do": "power_link", "radius": 40},
	}}
	if _, err := game.Call("run_plan", plan); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Minute)
	var raw json.RawMessage
	for time.Now().Before(deadline) {
		var err error
		raw, err = game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var st struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(raw, &st)
		if st.State == "done" {
			break
		}
		if st.State == "failed" || st.State == "blocked" {
			t.Fatalf("power_link failed: %s", raw)
		}
		time.Sleep(500 * time.Millisecond)
	}
	time.Sleep(2 * time.Second)
	reply, err := game.client.Exec(`/sc local l=game.surfaces.nauvis.find_entities_filtered{name="lab"}[1] local st={} for k,v in pairs(defines.entity_status) do st[v]=k end rcon.print(st[l.status] or "?")`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(reply, "no_power") {
		t.Fatalf("lab still has no power after power_link: %s plan=%s", reply, raw)
	}
	t.Logf("lab status: %s", strings.TrimSpace(reply))
}
