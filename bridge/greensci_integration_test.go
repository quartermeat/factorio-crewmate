package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGreenScienceDirectiveCompiles(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := all["green-science"].CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	steps := plan["steps"].([]map[string]any)
	stamps := 0
	recipes := map[string]bool{}
	for _, step := range steps {
		if step["do"] == "stamp" {
			if step["blueprint"] == "" {
				t.Fatal("green science stamp has no blueprint")
			}
			stamps++
		}
		if step["do"] == "set_recipe" {
			recipes[step["recipe"].(string)] = true
		}
	}
	if stamps != 1 {
		t.Fatalf("wanted one stamp, got %d", stamps)
	}
	for _, name := range []string{"iron-gear-wheel", "copper-cable", "electronic-circuit", "inserter", "transport-belt", "logistic-science-pack"} {
		if !recipes[name] {
			t.Fatalf("no assembler assigned %s", name)
		}
	}
	if !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "check_production" && step["item"] == "logistic-science-pack"
	}) {
		t.Fatal("green pack production is not checked")
	}
}

// The test starts with a fresh peaceful Space Age world. The only setup
// changes are research flags and game speed; Crew supplies every item.
func TestGreenScienceIntegration(t *testing.T) {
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

	daemon := &Daemon{Directives: "../directives"}
	deadline := time.Now().Add(60 * time.Minute)
	for _, name := range []string{"red-science-power", "green-science"} {
		if err := daemon.start(game, name, nil, false); err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		completed := false
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			raw, err := game.Call("plan_status", nil)
			if err != nil {
				t.Fatal(err)
			}
			var status struct {
				State, Error string
				Step, Steps  int
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("status: %s: %v", raw, err)
			}
			if status.State == "done" {
				completed = true
				break
			}
			if status.State != "running" {
				t.Fatalf("%s stopped at %d/%d: %s; status=%s", name, status.Step, status.Steps, status.Error, raw)
			}
		}
		if !completed {
			t.Fatalf("%s exceeded 60 minutes", name)
		}
	}

	result, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`local stats=f.get_item_production_statistics(s) local makers={} local made=0 ` +
		`for _,a in ipairs(s.find_entities_filtered{name="assembling-machine-1",force=f}) do ` +
		`local r=a.get_recipe() if r then makers[r.name]=(makers[r.name] or 0)+1 ` +
		`if r.name=="logistic-science-pack" then made=made+a.products_finished end end end ` +
		`local labs=s.find_entities_filtered{name="lab",force=f} ` +
		`local powered=false for _,lab in ipairs(labs) do ` +
		`for _,engine in ipairs(s.find_entities_filtered{name="steam-engine",force=f}) do ` +
		`if lab.electric_network_id and lab.electric_network_id==engine.electric_network_id then powered=true end end end ` +
		`rcon.print(helpers.table_to_json{made=made,used=stats.get_output_count("logistic-science-pack"),` +
		`red_used=stats.get_output_count("automation-science-pack"),` +
		`iron_chests=s.count_entities_filtered{name="iron-chest",force=f},` +
		`copper_chests=s.count_entities_filtered{name="wooden-chest",force=f},` +
		`makers=makers,labs=#labs,powered=powered})`)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Made         int `json:"made"`
		Used         int `json:"used"`
		Labs         int `json:"labs"`
		RedUsed      int `json:"red_used"`
		IronChests   int `json:"iron_chests"`
		CopperChests int `json:"copper_chests"`
		Makers       map[string]int
		Powered      bool
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(result)), &observed); err != nil {
		t.Fatalf("production result: %s: %v", result, err)
	}
	for _, recipe := range []string{"iron-gear-wheel", "copper-cable", "electronic-circuit", "inserter", "transport-belt", "logistic-science-pack"} {
		if observed.Makers[recipe] < 1 {
			t.Errorf("missing %s assembler: %+v", recipe, observed)
		}
	}
	if observed.Made < 1 || observed.Used < 1 || observed.RedUsed < 1 ||
		observed.IronChests < 4 || observed.CopperChests < 1 || observed.Labs < 1 || !observed.Powered {
		t.Fatalf("green science line incomplete: %+v", observed)
	}
	t.Logf("Crew's assemblers made %d green packs; powered labs consumed %d", observed.Made, observed.Used)
}
