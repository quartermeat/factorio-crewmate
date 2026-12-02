package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCoalFeedDirectiveCompiles(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := all["coal-feed"].CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	steps := plan["steps"].([]map[string]any)
	last := steps[len(steps)-1]
	if last["do"] != "coal_feed_scan" || last["radius"] != float64(256) || last["pole"] != "small-electric-pole" {
		t.Fatalf("unexpected coal-feed plan: %v", steps)
	}
}

// Crew makes every machine and belt from mined materials. Setup changes only
// research flags and game speed in a fresh peaceful Space Age world.
func TestCoalFeedIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player ` +
		`for _,name in ipairs{"automation","logistics","electronics","steam-power","electric-mining-drill"} do f.technologies[name].researched=true end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}

	daemon := &Daemon{Directives: "../directives"}
	deadline := time.Now().Add(60 * time.Minute)
	for _, name := range []string{"red-science-power", "coal-feed"} {
		if err := daemon.start(game, name, nil, false); err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		for {
			if time.Now().After(deadline) {
				t.Fatalf("%s exceeded 60 minutes", name)
			}
			raw, err := game.Call("plan_status", nil)
			if err != nil {
				t.Fatal(err)
			}
			var status struct {
				State, Error string
				Step, Steps  int
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("status %s: %v", raw, err)
			}
			if status.State == "done" {
				break
			}
			if status.State != "running" {
				if name == "coal-feed" {
					detail, detailErr := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
						`local out={boilers={},inserters={},poles={},drills={},engines={},belt_count=0,ghosts={}} ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,name="boiler"}) do out.boilers[#out.boilers+1]={position=e.position,box=e.bounding_box} end ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,type="inserter"}) do out.inserters[#out.inserters+1]={position=e.position,direction=e.direction,pickup=e.pickup_position,drop=e.drop_position,drop_target=e.drop_target and e.drop_target.name,pickup_target=e.pickup_target and e.pickup_target.name,status=e.status,network=e.electric_network_id} end ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,type="electric-pole"}) do out.poles[#out.poles+1]={position=e.position,network=e.electric_network_id} end ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,name="electric-mining-drill"}) do out.drills[#out.drills+1]={position=e.position,network=e.electric_network_id,status=e.status} end ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,name="steam-engine"}) do out.engines[#out.engines+1]={position=e.position,network=e.electric_network_id,output=e.energy_generated_last_tick} end ` +
						`out.belt_count=s.count_entities_filtered{force=f,name="transport-belt"} ` +
						`for _,e in ipairs(s.find_entities_filtered{force=f,name="entity-ghost"}) do out.ghosts[#out.ghosts+1]={position=e.position,name=e.ghost_name,direction=e.direction} end ` +
						`rcon.print(helpers.table_to_json(out))`)
					t.Logf("coal-feed geometry: %s (query error: %v)", detail, detailErr)
				}
				t.Fatalf("%s stopped at %d/%d: %s; status=%s", name, status.Step, status.Steps, status.Error, raw)
			}
			time.Sleep(2 * time.Second)
		}
	}
	if err := daemon.start(game, "coal-feed", nil, false); err != nil {
		t.Fatalf("rerun coal-feed: %v", err)
	}
	for {
		if time.Now().After(deadline) {
			t.Fatal("coal-feed idempotence check exceeded 60 minutes")
		}
		raw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			State string
			Steps int
			Log   []struct{ Outcome, Detail string }
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatalf("rerun status %s: %v", raw, err)
		}
		if status.State == "done" {
			// Plate top-ups may run again; a second feed for a fed boiler may not.
			for _, entry := range status.Log {
				if entry.Outcome == "planned" && strings.HasPrefix(entry.Detail, "boiler ") {
					t.Fatalf("coal-feed rerun planned another feed: %s", raw)
				}
			}
			break
		}
		if status.State != "running" {
			t.Fatalf("coal-feed rerun failed: %s", raw)
		}
		time.Sleep(500 * time.Millisecond)
	}

	// Two drills keep a roughly 180 kW load on the engine. At that rate the
	// original 100 hand-inserted coal last less than forty game minutes.
	start, err := game.client.Exec(`/sc rcon.print(game.tick)`)
	if err != nil {
		t.Fatal(err)
	}
	var startTick int
	if _, err := fmt.Sscan(strings.TrimSpace(start), &startTick); err != nil {
		t.Fatalf("tick %q: %v", start, err)
	}
	for {
		if time.Now().After(deadline) {
			t.Fatal("coal-feed observation exceeded 60 minutes")
		}
		time.Sleep(2 * time.Second)
		out, err := game.client.Exec(`/sc rcon.print(game.tick)`)
		if err != nil {
			t.Fatal(err)
		}
		var tick int
		if _, err := fmt.Sscan(strings.TrimSpace(out), &tick); err != nil {
			t.Fatalf("tick %q: %v", out, err)
		}
		if tick-startTick >= 150000 {
			break
		}
	}
	result, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`local b=s.find_entities_filtered{name="boiler",force=f} local e=s.find_entities_filtered{name="steam-engine",force=f} ` +
		`local d=s.find_entities_filtered{name="electric-mining-drill",force=f} local fuel=0 local output=0 ` +
		`for _,v in ipairs(b) do fuel=fuel+v.get_fuel_inventory().get_item_count("coal") end ` +
		`for _,v in ipairs(e) do output=output+v.energy_generated_last_tick end ` +
		`rcon.print(helpers.table_to_json{boilers=#b,drills=#d,fuel=fuel,output=output})`)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Boilers, Drills, Fuel int
		Output                float64
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(result)), &observed); err != nil {
		t.Fatalf("result %q: %v", result, err)
	}
	if observed.Boilers < 1 || observed.Drills < 2 || observed.Fuel < 1 || observed.Output <= 0 {
		t.Fatalf("coal loop stopped after hand fuel burned: %+v", observed)
	}
	t.Logf("coal loop still producing after forty game minutes: %+v", observed)
}
