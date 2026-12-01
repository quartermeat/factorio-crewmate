package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSciBlockDirectiveCompiles(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := all["science-block"].CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	steps := compiled["steps"].([]map[string]any)
	labels := map[string]bool{}
	stamps := map[string]string{}
	powerFound, powerSite := -1, -1
	for index, step := range steps {
		if step["do"] == "find_power" && powerFound < 0 {
			powerFound = index
		}
		if step["do"] == "find_site" && step["what"] == "shore" && powerSite < 0 {
			powerSite = index
		}
		if step["do"] == "stamp" {
			stamps[step["entity"].(string)] = step["blueprint"].(string)
		}
		if step["do"] != "label" {
			continue
		}
		name := step["name"].(string)
		if labels[name] {
			t.Fatalf("duplicate label %s", name)
		}
		labels[name] = true
	}
	for _, name := range []string{"block_iron_smelt", "block_copper_smelt"} {
		if !labels[name] {
			t.Fatalf("missing smelting loop %s", name)
		}
	}
	if !slices.ContainsFunc(steps, func(step map[string]any) bool {
		if step["do"] != "jump" || step["to"] != "block_copper_smelt" {
			return false
		}
		condition, _ := step["when"].(map[string]any)
		carrying, _ := condition["carrying"].(map[string]any)
		return carrying["item"] == "copper-plate" && carrying["less_than"] == float64(700)
	}) {
		t.Fatal("copper smelting loop retained iron defaults")
	}
	if stamps["offshore-pump"] != all["science-block-power"].Blueprint ||
		stamps["stone-furnace"] != all["science-block"].Blueprint {
		t.Fatal("steam and factory stamps lost their separate game-exported blueprints")
	}
	if powerFound < 0 || powerSite < 0 || powerFound >= powerSite {
		t.Fatal("the second steam block needs the existing power marks first")
	}
	for _, item := range []string{"automation-science-pack", "logistic-science-pack"} {
		if !slices.ContainsFunc(steps, func(step map[string]any) bool {
			return step["do"] == "check_production" && step["item"] == item && step["lab_at"] == "lab_1"
		}) {
			t.Fatalf("no shared-lab production check for %s", item)
		}
	}
	if !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "jump" && step["to"] == "science_block_fuel_loop"
	}) || !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "fuel_all" && step["minimum"] == float64(20)
	}) {
		t.Fatal("science block lacks its continuing coal refuel loop")
	}
}

// A fresh peaceful Space Age map. Setup changes only research flags and speed;
// Crew builds steam, drills, belts, furnaces, assemblers and labs from mined ore.
func TestSciBlockIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player ` +
		`for _,name in ipairs{"automation","logistics","electronics","steam-power","logistic-science-pack","electric-mining-drill"} do f.technologies[name].researched=true end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "logistics-2"}); err != nil {
		t.Fatalf("queue red and green research: %v", err)
	}
	deadline := time.Now().Add(70 * time.Minute)
	daemon := &Daemon{Directives: "../directives"}
	for _, name := range []string{"red-science-power", "science-block"} {
		if err := daemon.start(game, name, nil, false); err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			raw, err := game.Call("plan_status", nil)
			if err != nil {
				t.Fatal(err)
			}
			var status struct {
				Name, State, Error string
				Step, Steps        int
				Log                []struct{ Outcome, Detail string }
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("status %s: %v", raw, err)
			}
			if status.State == "done" {
				break
			}
			if name == "science-block" && status.State == "running" {
				verified := map[string]bool{}
				for _, entry := range status.Log {
					if entry.Outcome == "verified" {
						for _, pack := range []string{"automation-science-pack", "logistic-science-pack"} {
							if strings.Contains(entry.Detail, pack) {
								verified[pack] = true
							}
						}
					}
				}
				if verified["automation-science-pack"] && verified["logistic-science-pack"] {
					break
				}
			}
			if status.State != "running" {
				t.Fatalf("%s stopped at %d/%d: %s; status=%s", name, status.Step, status.Steps, status.Error, raw)
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("%s exceeded 70 minutes", name)
		}
	}

	result, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`local stats=f.get_item_production_statistics(s) local red,green=0,0 ` +
		`for _,a in ipairs(s.find_entities_filtered{name="assembling-machine-1",force=f}) do ` +
		`local r=a.get_recipe() if r then if r.name=="automation-science-pack" then red=red+a.products_finished ` +
		`elseif r.name=="logistic-science-pack" then green=green+a.products_finished end end end ` +
		`local labs=s.find_entities_filtered{name="lab",force=f} local engines=s.find_entities_filtered{name="steam-engine",force=f} ` +
		`local powered=0 for _,lab in ipairs(labs) do if engines[1] and lab.electric_network_id==engines[1].electric_network_id then powered=powered+1 end end ` +
		`local drills=s.find_entities_filtered{name="electric-mining-drill",force=f} local iron,copper,drill_powered=0,0,0 ` +
		`for _,drill in ipairs(drills) do if engines[1] and drill.electric_network_id==engines[1].electric_network_id then drill_powered=drill_powered+1 end local box=drill.bounding_box ` +
		`if s.count_entities_filtered{name="iron-ore",area=box}>0 then iron=iron+1 end ` +
		`if s.count_entities_filtered{name="copper-ore",area=box}>0 then copper=copper+1 end end ` +
		`rcon.print(helpers.table_to_json{red=red,green=green,red_used=stats.get_output_count("automation-science-pack"),` +
		`green_used=stats.get_output_count("logistic-science-pack"),labs=#labs,powered=powered,iron=iron,copper=copper,drill_powered=drill_powered,` +
		`belts=s.count_entities_filtered{name="transport-belt",force=f},chests=s.count_entities_filtered{type="container",force=f},` +
		`progress=f.research_progress,completed=f.technologies["logistics-2"].researched})`)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Red, Green, RedUsed, GreenUsed int
		Labs, Powered, Iron, Copper    int
		DrillPowered                   int `json:"drill_powered"`
		Belts, Chests                  int
		Progress                       float64
		Completed                      bool
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(result)), &observed); err != nil {
		t.Fatalf("science block result: %q: %v", result, err)
	}
	// Labs drain packs by durability, so the consumed counters lag; progress on a
	// red+green technology is the proof that labs used both packs.
	if observed.Red < 1 || observed.Green < 1 ||
		observed.Labs < 4 || observed.Powered < 4 || observed.Iron < 4 || observed.Copper < 2 || observed.DrillPowered < 6 ||
		observed.Belts < 100 || observed.Chests != 0 || (observed.Progress <= 0 && !observed.Completed) {
		t.Fatalf("science block incomplete: %+v", observed)
	}
	t.Logf("science block made red=%d green=%d; labs used red=%d green=%d; research progress=%.3f", observed.Red, observed.Green, observed.RedUsed, observed.GreenUsed, observed.Progress)
}
