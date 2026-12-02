package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLabGrowDirectiveCompiles(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := all["lab-expand"].CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	steps := compiled["steps"].([]map[string]any)
	want := []string{"lab_expand_prepare", "make", "lab_expand_mark", "build_ghosts", "power_link", "lab_expand_verify"}
	for _, verb := range want {
		found := false
		for _, step := range steps {
			if step["do"] == verb {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("lab-expand missing %s", verb)
		}
	}
}

// Starts with a fresh peaceful world. Only research flags and game speed are
// changed by console; Crew gathers and places every material itself.
func TestLabGrowIntegration(t *testing.T) {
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
		t.Fatal(err)
	}
	deadline := time.Now().Add(80 * time.Minute)
	daemon := &Daemon{Directives: "../directives"}
	for _, name := range []string{"red-science-power", "science-block"} {
		if err := daemon.start(game, name, nil, false); err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		for {
			status := labGrowPlanStatus(t, game)
			if status.State == "done" {
				break
			}
			if status.State != "running" {
				t.Fatalf("%s stopped at %d/%d: %s", name, status.Step, status.Steps, status.Error)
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
					break // science-block continues its fuel loop indefinitely.
				}
			}
			if !time.Now().Before(deadline) {
				t.Fatal("science block exceeded 80 minutes")
			}
			time.Sleep(2 * time.Second)
		}
	}
	before := labGrowSnapshot(t, game)
	if len(before.Labs) < 4 {
		t.Fatalf("science block has only %d labs", len(before.Labs))
	}
	if err := daemon.start(game, "lab-expand", nil, false); err != nil {
		t.Fatal(err)
	}
	for {
		status := labGrowPlanStatus(t, game)
		if status.State == "done" {
			break
		}
		if status.State != "running" {
			t.Fatalf("lab-expand stopped at %d/%d: %s", status.Step, status.Steps, status.Error)
		}
		if !time.Now().Before(deadline) {
			t.Fatal("lab-expand exceeded 80 minutes")
		}
		time.Sleep(2 * time.Second)
	}
	old := map[string]bool{}
	for _, lab := range before.Labs {
		old[lab.Position] = true
	}
	if labGrowSnapshot(t, game).Completed {
		// Construction can finish this technology before the new lab can use
		// any packs. Requeue it so the feeder is observed during research.
		reply, err := game.client.Exec(`/sc game.forces.player.technologies["logistics-2"].researched=false rcon.print("ready")`)
		if err != nil || !strings.Contains(reply, "ready") {
			t.Fatalf("reset research: %q %v", reply, err)
		}
		if _, err := game.Call("queue_research", map[string]any{"tech": "logistics-2"}); err != nil {
			t.Fatal(err)
		}
		before.Completed = false
		before.Progress = 0
	}
	var newLab labGrowLab
	seenPacks, seenResearch := false, false
	for time.Now().Before(deadline) {
		after := labGrowSnapshot(t, game)
		if len(after.Labs) <= len(before.Labs) {
			t.Fatalf("lab count did not rise: %d -> %d", len(before.Labs), len(after.Labs))
		}
		for _, lab := range after.Labs {
			if !old[lab.Position] {
				newLab = lab
			}
		}
		if newLab.Position == "" {
			t.Fatal("could not identify new lab")
		}
		seenPacks = seenPacks || newLab.Packs > 0
		seenResearch = seenResearch || (after.Completed && !before.Completed) || after.Progress > before.Progress
		if seenPacks && seenResearch {
			t.Logf("lab row %d -> %d; new lab packs=%d; research %.3f -> %.3f", len(before.Labs), len(after.Labs), newLab.Packs, before.Progress, after.Progress)
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("new lab at %s: received packs=%t, research progressed=%t", newLab.Position, seenPacks, seenResearch)
}

type labGrowPlan struct {
	Name, State, Error string
	Step, Steps        int
	Log                []struct{ Outcome, Detail string }
}

func labGrowPlanStatus(t *testing.T, game *Game) labGrowPlan {
	t.Helper()
	raw, err := game.Call("plan_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	var status labGrowPlan
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatalf("plan status %s: %v", raw, err)
	}
	return status
}

type labGrowLab struct {
	Position string
	Packs    int
}
type labGrowState struct {
	Labs      []labGrowLab
	Progress  float64
	Completed bool
}

func labGrowSnapshot(t *testing.T, game *Game) labGrowState {
	t.Helper()
	reply, err := game.client.Exec(`/sc local f=game.forces.player local labs={} ` +
		`for _,e in ipairs(game.surfaces.nauvis.find_entities_filtered{name="lab",force=f}) do ` +
		`labs[#labs+1]={position=string.format("%.1f,%.1f",e.position.x,e.position.y),` +
		`packs=e.get_item_count("automation-science-pack")+e.get_item_count("logistic-science-pack")} end ` +
		`rcon.print(helpers.table_to_json{labs=labs,progress=f.research_progress,completed=f.technologies["logistics-2"].researched})`)
	if err != nil {
		t.Fatal(err)
	}
	var state labGrowState
	if err := json.Unmarshal([]byte(strings.TrimSpace(reply)), &state); err != nil {
		t.Fatalf("lab snapshot %q: %v", reply, err)
	}
	return state
}
