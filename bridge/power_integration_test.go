package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The two smelting loops must remain distinct after include expansion; a jump
// back into the iron loop would keep the fresh-start directive from progressing.
func TestFirstPowerCompilesTwoSmeltingLoops(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	first := all["first-power"]
	if first == nil {
		t.Fatal("first-power directive is missing")
	}
	payload, err := first.CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload["requires"].([]map[string]any)) != 0 {
		t.Fatal("fresh-start directive requires supplies before it can mine")
	}
	labels := map[string]bool{}
	jumps := map[string]string{}
	placed := 0
	inserted := map[string]int{}
	mined := map[string]int{}
	for _, step := range payload["steps"].([]map[string]any) {
		if step["do"] == "label" {
			labels[step["name"].(string)] = true
		}
		if step["do"] == "jump" {
			when, _ := step["when"].(map[string]any)
			carrying, _ := when["carrying"].(map[string]any)
			jumps[step["to"].(string)], _ = carrying["item"].(string)
		}
		if step["do"] == "make" && step["item"] == "stone-furnace" {
			when, _ := step["when"].(map[string]any)
			exists, _ := when["exists"].(map[string]any)
			if exists["entity"] != "stone-furnace" || exists["within"] != float64(512) {
				t.Fatalf("furnace make can repeat away from the ovens: %v", step)
			}
		}
		if step["do"] == "place" && step["entity"] == "stone-furnace" {
			placed++
			when, _ := step["when"].(map[string]any)
			exists, _ := when["exists"].(map[string]any)
			if exists["entity"] != "stone-furnace" || exists["within"] != float64(512) {
				t.Fatalf("furnace place can skip or repeat after a mining trip: %v", step)
			}
		}
		if step["do"] == "insert" && step["into"] == "stone-furnace" {
			item, _ := step["item"].(string)
			inserted[item]++
			if step["radius"] != float64(512) {
				t.Fatalf("%s insert cannot return to the furnace: %v", item, step)
			}
		}
		if step["do"] == "mine" && step["when"] != nil &&
			(step["resource"] == "coal" || step["resource"] == "iron-ore" || step["resource"] == "copper-ore") {
			item := step["resource"].(string)
			mined[item]++
			when, _ := step["when"].(map[string]any)
			carrying, _ := when["carrying"].(map[string]any)
			machine, _ := when["machine"].(map[string]any)
			// Fuel is fetched whenever pockets run low: a furnace that holds coal
			// but no ore must not stop the trip that fuels the one holding ore.
			if carrying["item"] != item || (item != "coal" && (machine["item"] != item || machine["within"] != float64(512))) {
				t.Fatalf("%s top-up cannot track furnace supply after moving: %v", item, step)
			}
		}
	}
	if !labels["first-power-iron"] || !labels["first-power-copper"] {
		t.Fatalf("smelt loops collapsed into one: %v", labels)
	}
	if jumps["first-power-iron"] != "iron-plate" || jumps["first-power-copper"] != "copper-plate" {
		t.Fatalf("smelt loops check the wrong plates: %v", jumps)
	}
	if placed != 4 || inserted["coal"] != 4 || inserted["iron-ore"] != 2 || inserted["copper-ore"] != 2 ||
		mined["coal"] != 2 || mined["iron-ore"] != 1 || mined["copper-ore"] != 1 {
		t.Fatalf("smelt steps missing: placed=%d inserted=%v mined=%v", placed, inserted, mined)
	}
}

// This fixture has the three expansion mods enabled. The shared hostTestWorld
// deliberately disables them for the older base-game tests.
func hostSpaceAgePowerWorld(t *testing.T) *Game {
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
	contents := fmt.Sprintf("[path]\nread-data=__PATH__executable__/../../data\nwrite-data=%s\n", work)
	if err := os.WriteFile(config, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	mapGen := filepath.Join(work, "map-gen-settings.json")
	// Fixed seed with accessible water; nothing is prebuilt or pre-researched.
	settings := `{"seed":20260912,"autoplace_controls":{"water":{"frequency":3,"size":3}}}`
	if err := os.WriteFile(mapGen, []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(work, "test.zip")
	create := exec.Command(factorio, "--create", save, "--config", config, "--mod-directory", mods,
		"--map-gen-settings", mapGen)
	if output, err := create.CombinedOutput(); err != nil {
		t.Fatalf("map creation failed: %v\n%s", err, output)
	}
	port := freePort(t)
	serverSettingsPath := filepath.Join(work, "server-settings.json")
	if err := os.WriteFile(serverSettingsPath, serverSettings(), 0o644); err != nil {
		t.Fatal(err)
	}
	server := exec.Command(factorio, "--start-server", save, "--config", config,
		"--mod-directory", mods, "--server-settings", serverSettingsPath,
		"--port", freePort(t), "--rcon-port", port, "--rcon-password", "integration")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		server.Process.Signal(syscall.SIGTERM)
		server.Wait()
	})
	client := waitForRCON(t, "127.0.0.1:"+port, "integration")
	t.Cleanup(func() { client.Close() })
	return &Game{client: client}
}

// From an empty character and unresearched Space Age force, Crew does all the
// mining, smelting, hand crafting and construction. Read-only scenario probes
// inspect the result; they never grant research, insert supplies or move Crew.
func TestIntegrationFirstPower(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostSpaceAgePowerWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	initial, err := game.client.Exec(`/sc local f=game.forces.player local b=game.surfaces.nauvis.find_entities_filtered{name="character"}[1] ` +
		`rcon.print(helpers.table_to_json{iron=f.technologies["steam-power"].researched,copper=f.technologies["electronics"].researched,` +
		`lab=f.technologies["automation-science-pack"].researched,items=b.get_main_inventory().get_item_count()})`)
	if err != nil {
		t.Fatal(err)
	}
	var fresh struct {
		Iron, Copper, Lab bool
		Items             int
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(initial)), &fresh); err != nil {
		t.Fatalf("fresh-world probe: %s: %v", initial, err)
	}
	if fresh.Iron || fresh.Copper || fresh.Lab || fresh.Items != 0 {
		t.Fatalf("test did not start fresh: %+v", fresh)
	}
	d := &Daemon{Directives: "../directives"}
	if err := d.start(game, "first-power", nil, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(40 * time.Minute)
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var plan struct {
			State, Error string
			Step, Steps  int
		}
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatalf("plan status: %s: %v", raw, err)
		}
		if plan.State == "failed" {
			t.Fatalf("first power stopped at %d/%d: %s", plan.Step, plan.Steps, plan.Error)
		}
		if plan.State == "done" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	status, err := game.Call("plan_status", nil)
	if err != nil || !strings.Contains(string(status), `"state":"done"`) {
		t.Fatalf("first power did not finish: %s %v", status, err)
	}
	// An electric network ID only proves wiring. A charged lab over 600 game
	// ticks, with fuel still in the boiler, proves the block delivers power.
	var firstTick int
	for {
		probe, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player ` +
			`local lab=s.find_entities_filtered{name="lab",force=f}[1] ` +
			`local boiler=s.find_entities_filtered{name="boiler",force=f}[1] ` +
			`rcon.print(helpers.table_to_json{tick=game.tick,lab=lab~=nil,energy=lab and lab.energy or 0,` +
			`no_power=not lab or lab.status==defines.entity_status.no_power,` +
			`fuel=boiler and boiler.get_fuel_inventory() and boiler.get_fuel_inventory().get_item_count("coal") or 0,` +
			`steam=f.technologies["steam-power"].researched,electronics=f.technologies["electronics"].researched,` +
			`science=f.technologies["automation-science-pack"].researched,` +
			`packs=lab and lab.get_item_count("automation-science-pack") or 0})`)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Tick                                      int
			Lab, NoPower, Steam, Electronics, Science bool
			Energy                                    float64
			Fuel, Packs                               int
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(probe)), &state); err != nil {
			t.Fatalf("power probe: %s: %v", probe, err)
		}
		if !state.Lab || state.NoPower || state.Energy <= 0 || state.Fuel <= 0 || state.Packs <= 0 ||
			!state.Steam || !state.Electronics || !state.Science {
			t.Fatalf("power or unlock failed: %+v", state)
		}
		if firstTick == 0 {
			firstTick = state.Tick
		}
		if state.Tick-firstTick >= 600 {
			return
		}
		time.Sleep(time.Second)
	}
}
