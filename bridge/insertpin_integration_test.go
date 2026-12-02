package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// insert with into + x,y must fill the machine at x,y, never a nearer one of
// the same name, and must fail when nothing of that name stands there.
func TestInsertPinnedIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	if _, err := game.Call("summon", map[string]any{}); err != nil {
		t.Fatalf("summon: %v", err)
	}
	// Test setup only: two chests beside the body, coal in its pockets.
	setup := `/sc local c=game.surfaces.nauvis.find_entities_filtered{type="character"}[1] local p=c.position ` +
		`local s=game.surfaces.nauvis ` +
		`local near=s.create_entity{name="iron-chest",position={p.x+2,p.y},force=c.force} ` +
		`local far=s.create_entity{name="iron-chest",position={p.x+6,p.y},force=c.force} ` +
		`c.insert{name="coal",count=50} rcon.print(far.position.x..","..far.position.y..",ok")`
	reply, err := game.client.Exec(setup)
	if err != nil || !strings.Contains(reply, "ok") {
		t.Fatalf("setup: %q %v", reply, err)
	}
	var fx, fy float64
	parts := strings.Split(strings.TrimSpace(reply), ",")
	if err := json.Unmarshal([]byte(parts[0]), &fx); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(parts[1]), &fy); err != nil {
		t.Fatal(err)
	}
	run := func(steps []map[string]any) (string, string) {
		if _, err := game.Call("run_plan", map[string]any{"name": "pin", "steps": steps}); err != nil {
			t.Fatalf("run_plan: %v", err)
		}
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			raw, err := game.Call("plan_status", map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			var status struct{ State, Error string }
			_ = json.Unmarshal(raw, &status)
			if status.State == "done" || status.State == "failed" {
				return status.State, status.Error
			}
			time.Sleep(time.Second)
		}
		t.Fatal("plan never finished")
		return "", ""
	}
	state, why := run([]map[string]any{{"do": "insert", "into": "iron-chest", "item": "coal", "count": 20, "x": fx, "y": fy}})
	if state != "done" {
		t.Fatalf("pinned insert failed: %s", why)
	}
	check := `/sc local s=game.surfaces.nauvis local o={} for _,e in pairs(s.find_entities_filtered{name="iron-chest"}) do ` +
		`o[#o+1]=string.format("%.1f=%d",e.position.x,e.get_item_count("coal")) end rcon.print(table.concat(o," "))`
	counts, _ := game.client.Exec(check)
	if !strings.Contains(counts, formatX(fx)+"=20") {
		t.Fatalf("coal did not go to the far chest at %v: %s", fx, counts)
	}
	state, why = run([]map[string]any{{"do": "insert", "into": "iron-chest", "item": "coal", "count": 5, "x": fx + 20, "y": fy}})
	if state != "failed" || !strings.Contains(why, "to fill") {
		t.Fatalf("insert at an empty spot should fail, got %s: %s", state, why)
	}
}

func formatX(x float64) string {
	b, _ := json.Marshal(x)
	s := string(b)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
