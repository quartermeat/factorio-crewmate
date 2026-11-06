package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Exercise the actual research -> request -> furnace -> crafting path. Partial
// stock catches the difference between a shortage and smelt's final total.
func TestIntegrationResearchSmeltsLabIngredients(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	// Small, controlled starting site. Only test fixtures create materials; Crew
	// must mine, smelt, and craft using the normal game-side handlers.
	setup := `/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`for _, e in pairs(s.find_entities_filtered{area={{-20,-20},{20,20}}}) do if e.type ~= "character" then e.destroy() end end ` +
		`local tiles={} for x=-20,20 do for y=-20,20 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`for i,name in ipairs({"stone","coal","iron-ore","copper-ore"}) do s.create_entity{name=name,position={i*3,8},amount=10000} end ` +
		`for _,tech in pairs(f.technologies["automation-science-pack"].prerequisites) do tech.research_recursive() end ` +
		`f.cancel_current_research() ` +
		`local b=s.find_entities_filtered{name="character"}[1] b.get_main_inventory().clear() ` +
		`b.insert{name="iron-plate",count=10} b.insert{name="copper-plate",count=5} b.insert{name="coal",count=50} ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %s", err, reply)
	}
	if _, err := game.Call("set_personalities", map[string]any{"personalities": []map[string]any{
		{"name": "lab-test", "research_path": []string{"automation-science-pack"}},
	}}); err != nil {
		t.Fatal(err)
	}
	// Pursuing a research goal by itself is automatic work, which is off unless
	// the player asks for it.
	if _, err := game.Call("auto", map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := game.Call("personality", map[string]any{"primary": "lab-test"}); err != nil {
		t.Fatal(err)
	}
	d := &Daemon{Directives: "../directives"}
	var jobs []string
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		raw, err := game.Call("take_requests", nil)
		if err != nil {
			t.Fatal(err)
		}
		var pending struct {
			Requests []struct {
				Directive  string         `json:"directive"`
				Parameters map[string]any `json:"parameters"`
			} `json:"requests"`
		}
		if err := json.Unmarshal(raw, &pending); err != nil {
			t.Fatal(err)
		}
		for _, request := range pending.Requests {
			t.Logf("requested %s %v", request.Directive, request.Parameters)
			jobs = append(jobs, request.Directive)
			if request.Directive == "smelt" {
				want := float64(15)
				if request.Parameters["plate"] == "iron-plate" {
					want = 36
				}
				if request.Parameters["count"] != want {
					t.Fatalf("wrong final stock target: %v", request.Parameters)
				}
			}
			if err := d.start(game, request.Directive, request.Parameters, true); err != nil {
				t.Fatal(err)
			}
		}
		raw, err = game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var plan struct{ State, Error string }
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatal(err)
		}
		if plan.State == "failed" {
			t.Fatalf("research work failed: %s", raw)
		}
		reply, err := game.client.Exec(`/sc local b=game.surfaces.nauvis.find_entities_filtered{name="character"}[1] rcon.print(b.get_item_count("lab") .. ":" .. tostring(game.forces.player.technologies["automation-science-pack"].researched))`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(reply) == "1:true" {
			if strings.Join(jobs, ",") != "smelt,smelt,make" {
				t.Fatalf("unexpected research work sequence: %v", jobs)
			}
			// Asking again while the lab is already carried must not credit a
			// second craft. Inventory possession alone is not production.
			if err := d.start(game, "make", map[string]any{"item": "lab", "count": float64(1)}, false); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			produced, err := game.client.Exec(`/sc rcon.print(game.forces.player.get_item_production_statistics(game.surfaces.nauvis).get_input_count("lab"))`)
			if err != nil || strings.TrimSpace(produced) != "1" {
				t.Fatalf("expected exactly one real lab craft credited: %s %v", produced, err)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	state, _ := game.Call("plan_status", nil)
	var last struct {
		State, Doing, Error string
		Step                int
	}
	json.Unmarshal(state, &last)
	production, _ := game.client.Exec(`/sc local f=game.forces.player rcon.print(f.get_item_production_statistics(game.surfaces.nauvis).get_input_count("lab") .. ":" .. tostring(f.technologies["automation-science-pack"].researched))`)
	t.Fatalf("lab unlock did not finish; jobs=%v plan=%+v production:researched=%s", jobs, last, production)
}
