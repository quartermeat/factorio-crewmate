package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRedScienceDirectivesCompile(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"red-science-power", "red-science"} {
		plan, err := all[name].CompileWith(Spot{}, nil, all)
		if err != nil {
			t.Fatal(err)
		}
		steps := plan["steps"].([]map[string]any)
		labels := map[string]bool{}
		stamps := 0
		for _, step := range steps {
			if step["do"] == "label" {
				label := step["name"].(string)
				if labels[label] {
					t.Fatalf("%s has duplicate label %s", name, label)
				}
				labels[label] = true
			}
			if step["do"] == "stamp" {
				if step["blueprint"] == "" {
					t.Fatalf("%s has empty blueprint", name)
				}
				stamps++
			}
		}
		if name == "red-science" && !slices.ContainsFunc(steps, func(step map[string]any) bool { return step["do"] == "power_link" }) {
			t.Fatalf("%s leaves the belt-end inserter unpowered: no power_link step", name)
		}
		if stamps != 1 {
			t.Fatalf("%s needs one blueprint stamp, got %d", name, stamps)
		}
	}
}

// A fresh Space Age map, no item grants and no real-machine fixtures. The only
// test setup is the milestone's starting research and accelerated game time.
// Crew must gather, craft and build both the small steam block and the line.
func TestRedScienceIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player ` +
		`for _,name in ipairs{"automation","automation-science-pack","electronics","steam-power"} do f.technologies[name].researched=true end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "logistics"}); err != nil {
		t.Fatalf("queue red-science research: %v", err)
	}

	daemon := &Daemon{Directives: "../directives"}
	deadline := time.Now().Add(45 * time.Minute)
	for _, name := range []string{"red-science-power", "red-science"} {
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
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("status: %s: %v", raw, err)
			}
			if status.State == "done" {
				break
			}
			if status.State != "running" {
				t.Fatalf("%s stopped at %d/%d: %s; status=%s", name, status.Step, status.Steps, status.Error, raw)
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("%s exceeded 45 minutes", name)
		}
	}

	result, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
		`local stats=f.get_item_production_statistics(s) ` +
		`local labs=s.find_entities_filtered{name="lab",force=f} ` +
		`local engines=s.find_entities_filtered{name="steam-engine",force=f} ` +
		`local red_makers=0 local gear_makers=0 local assembler_made=0 ` +
		`for _,a in ipairs(s.find_entities_filtered{name="assembling-machine-1",force=f}) do ` +
		`local recipe=a.get_recipe() if recipe then if recipe.name=="automation-science-pack" then red_makers=red_makers+1 assembler_made=assembler_made+a.products_finished elseif recipe.name=="iron-gear-wheel" then gear_makers=gear_makers+1 end end end ` +
		`local powered=false for _,lab in ipairs(labs) do if engines[1] and lab.electric_network_id and lab.electric_network_id==engines[1].electric_network_id then powered=true end end ` +
		`rcon.print(helpers.table_to_json{made=stats.get_input_count("automation-science-pack"),used=stats.get_output_count("automation-science-pack"),` +
		`drills=s.count_entities_filtered{name="burner-mining-drill",force=f},assemblers=s.count_entities_filtered{name="assembling-machine-1",force=f},` +
		`red_makers=red_makers,gear_makers=gear_makers,assembler_made=assembler_made,labs=#labs,powered=powered})`)
	if err != nil {
		t.Fatal(err)
	}
	var observed struct {
		Made          int  `json:"made"`
		Used          int  `json:"used"`
		Drills        int  `json:"drills"`
		Assemblers    int  `json:"assemblers"`
		RedMakers     int  `json:"red_makers"`
		GearMakers    int  `json:"gear_makers"`
		AssemblerMade int  `json:"assembler_made"`
		Labs          int  `json:"labs"`
		Powered       bool `json:"powered"`
	}
	if dbg, err := game.client.Exec(`/sc local o={} for _,a in ipairs(game.surfaces.nauvis.find_entities_filtered{name="assembling-machine-1"}) do local r=a.get_recipe() o[#o+1]=string.format("%.1f,%.1f %s finished=%d status=%d",a.position.x,a.position.y,r and r.name or "none",a.products_finished,a.status or -1) end rcon.print(table.concat(o," | "))`); true {
		t.Logf("assemblers: %q err=%v", dbg, err)
	}
	if raw, err := game.Call("plan_status", nil); err == nil {
		var st struct {
			Log []struct {
				Detail, Outcome string
				Step            int
			}
		}
		_ = json.Unmarshal(raw, &st)
		for _, l := range st.Log {
			if l.Outcome == "recipe" || l.Outcome == "produced" || l.Outcome == "stamped" || l.Outcome == "built" {
				t.Logf("log %d %s %s", l.Step, l.Outcome, l.Detail)
			}
		}
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(result)), &observed); err != nil {
		t.Fatalf("production result: %s: %v", result, err)
	}
	if observed.Made < 1 || observed.AssemblerMade < 1 || observed.Used < 1 || observed.Drills < 2 ||
		observed.Assemblers < 2 || observed.RedMakers < 1 || observed.GearMakers < 1 ||
		observed.Labs < 1 || !observed.Powered {
		t.Fatalf("red science line incomplete: %+v", observed)
	}
	t.Logf("Crew's line made %d packs; powered labs consumed %d", observed.Made, observed.Used)
}

// Peaceful mode isolates logistics from combat while retaining ordinary ore,
// water and collision rules. The live campaign's map settings are untouched.
func hostRedScienceWorld(t *testing.T) *Game {
	t.Helper()
	return hostSeededWorld(t, 20260912)
}

// hostSeededWorld is hostRedScienceWorld on a chosen map seed (peaceful).
func hostSeededWorld(t *testing.T, seed int64) *Game {
	t.Helper()
	factorio := *executable
	if _, err := os.Stat(factorio); err != nil {
		t.Skipf("no Factorio at %s", factorio)
	}
	work := t.TempDir()
	mods := filepath.Join(work, "mods")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	source, err := filepath.Abs("../mod")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, filepath.Join(mods, "crewmate")); err != nil {
		t.Fatal(err)
	}
	modList := `{"mods":[{"name":"base","enabled":true},{"name":"crewmate","enabled":true},` +
		`{"name":"space-age","enabled":true},{"name":"quality","enabled":true},` +
		`{"name":"elevated-rails","enabled":true},{"name":"recycler","enabled":true}]}`
	if err := os.WriteFile(filepath.Join(mods, "mod-list.json"), []byte(modList), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(work, "config.ini")
	if err := os.WriteFile(config, []byte(fmt.Sprintf("[path]\nread-data=__PATH__executable__/../../data\nwrite-data=%s\n", work)), 0o644); err != nil {
		t.Fatal(err)
	}
	mapSettings := filepath.Join(work, "map-gen-settings.json")
	if err := os.WriteFile(mapSettings, []byte(fmt.Sprintf(`{"seed":%d,"peaceful_mode":true}`, seed)), 0o644); err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(work, "test.zip")
	create := exec.Command(factorio, "--create", save, "--config", config, "--mod-directory", mods, "--map-gen-settings", mapSettings)
	if output, err := create.CombinedOutput(); err != nil {
		t.Fatalf("map creation: %v\n%s", err, output)
	}
	settings := filepath.Join(work, "server-settings.json")
	if err := os.WriteFile(settings, serverSettings(), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	server := exec.Command(factorio, "--start-server", save, "--config", config, "--mod-directory", mods,
		"--server-settings", settings, "--port", freePort(t), "--rcon-port", port, "--rcon-password", "integration")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Process.Signal(syscall.SIGTERM); server.Wait() })
	client := waitForRCON(t, "127.0.0.1:"+port, "integration")
	t.Cleanup(func() { client.Close() })
	return &Game{client: client}
}
