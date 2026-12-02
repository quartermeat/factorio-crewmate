package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChemSciDirectivesCompile(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"oil-block", "chem-science"} {
		compiled, err := all[name].CompileWith(Spot{}, nil, all)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		steps := compiled["steps"].([]map[string]any)
		labels := map[string]bool{}
		for _, step := range steps {
			if step["do"] == "label" {
				label := step["name"].(string)
				if labels[label] {
					t.Fatalf("%s has duplicate label %s", name, label)
				}
				labels[label] = true
			}
			if step["do"] == "stamp" && step["blueprint"] == "" {
				t.Fatalf("%s has an empty blueprint stamp", name)
			}
		}
		if !slices.ContainsFunc(steps, func(step map[string]any) bool { return step["do"] == "fuel_watch" }) {
			t.Fatalf("%s has no boiler fuel watch", name)
		}
	}
	chem, _ := all["chem-science"].CompileWith(Spot{}, nil, all)
	if !slices.ContainsFunc(chem["steps"].([]map[string]any), func(step map[string]any) bool {
		return step["do"] == "item_link" && step["target"] == "lab" && step["from"] == "assembling-machine-2_3"
	}) {
		t.Fatal("chemical science output is not linked to the shared labs")
	}
}

// The setup changes research flags and game speed only. Crew builds every
// machine and supplies every item on a fresh peaceful Space Age map.
func TestChemSciIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	// The live campaign seed: its crude oil lies about 330 tiles from spawn.
	// Seed 20260912 has none within reach of a 1000-tile search.
	game := hostSeededWorld(t, 3982612169)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player ` +
		`for _,name in ipairs{"automation","logistics","electronics","steam-power",` +
		`"logistic-science-pack","electric-mining-drill","steel-processing",` +
		`"oil-gathering","oil-processing","plastics","sulfur-processing","automation-2",` +
		`"engine","advanced-circuit","chemical-science-pack"} do f.technologies[name].researched=true end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "logistics-2"}); err != nil {
		t.Fatalf("queue red and green research: %v", err)
	}
	deadline := time.Now().Add(90 * time.Minute)
	daemon := &Daemon{Directives: "../directives"}
	for _, name := range []string{"red-science-power", "science-block", "oil-block", "chem-science"} {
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
				State, Error string
				Step, Steps  int
				Log          []struct{ Outcome, Detail string }
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("status %s: %v", raw, err)
			}
			if status.State == "done" {
				break
			}
			if status.State != "running" {
				carrying, carryErr := game.Call("carrying", nil)
				if carryErr != nil {
					t.Fatalf("%s stopped at %d/%d: %s (carrying: %v)", name, status.Step, status.Steps, status.Error, carryErr)
				}
				t.Fatalf("%s stopped at %d/%d: %s; carrying=%s; plan=%s", name, status.Step, status.Steps, status.Error, carrying, raw)
			}
			if name == "science-block" {
				red, green := false, false
				for _, entry := range status.Log {
					if entry.Outcome == "verified" {
						red = red || strings.Contains(entry.Detail, "automation-science-pack")
						green = green || strings.Contains(entry.Detail, "logistic-science-pack")
					}
				}
				if red && green {
					break
				}
			}
			if name == "chem-science" && chemSciProgress(t, game) {
				break
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("%s exceeded 90 minutes", name)
		}
		if name == "science-block" {
			if _, err := game.Call("queue_research", map[string]any{"tech": "processing-unit"}); err != nil {
				t.Fatalf("queue blue research: %v", err)
			}
		}
	}
	if !chemSciProgress(t, game) {
		t.Fatal("blue science made no research progress")
	}
}

func chemSciProgress(t *testing.T, game *Game) bool {
	t.Helper()
	reply, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`local blue=0 for _,a in ipairs(s.find_entities_filtered{name="assembling-machine-2",force=f}) do ` +
		`local r=a.get_recipe() if r and r.name=="chemical-science-pack" then blue=blue+a.products_finished end end ` +
		`rcon.print(helpers.table_to_json{blue=blue,progress=f.research_progress,` +
		`active=f.current_research and f.current_research.name or "",` +
		`completed=f.technologies["processing-unit"].researched,` +
		`labs=s.count_entities_filtered{name="lab",force=f},` +
		`pumps=s.count_entities_filtered{name="pumpjack",force=f},` +
		`refineries=s.count_entities_filtered{name="oil-refinery",force=f}})`)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Blue, Labs, Pumps, Refineries int
		Progress                      float64
		Active                        string
		Completed                     bool
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(reply)), &observed); err != nil {
		t.Fatalf("blue science result %q: %v", reply, err)
	}
	return observed.Blue > 0 && ((observed.Active == "processing-unit" && observed.Progress > 0) || observed.Completed) &&
		observed.Labs >= 4 && observed.Pumps >= 1 && observed.Refineries >= 1
}
