package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIntegrationSalvage(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostSalvageWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	// The generated map may omit freeplay's crash-site setup. Put genuine
	// crash-site prototypes and real items on clear ground as test setup.
	setup := `/sc local s=game.surfaces.nauvis ` +
		`for _,e in pairs(s.find_entities_filtered{area={{-20,-20},{20,20}}}) do if e.type~="character" then e.destroy() end end ` +
		`local tiles={} for x=-20,20 do for y=-20,20 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
		`local a=s.create_entity{name="crash-site-spaceship-wreck-big-1",position={8,0},force="neutral"} ` +
		`local b=s.create_entity{name="crash-site-spaceship-wreck-medium-1",position={3,7},force="neutral"} ` +
		`local c=s.create_entity{name="crash-site-spaceship",position={-9,-12},force="neutral"} ` +
		`if a and b then a.get_inventory(defines.inventory.chest).insert{name="iron-plate",count=2} ` +
		`b.get_inventory(defines.inventory.chest).insert{name="copper-plate",count=3} end ` +
		`if c then c.get_inventory(defines.inventory.chest).insert{name="firearm-magazine",count=8} end ` +
		`local crew=s.find_entities_filtered{name="character",force="player"}[1] ` +
		`if crew then crew.get_main_inventory().clear() end ` +
		`rcon.print(a and b and c and crew and "ready" or "failed")`
	reply, err := game.client.Exec(setup)
	if err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %s: %v", reply, err)
	}
	directives, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := directives["salvage"].Compile(Spot{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := game.Call("run_plan", compiled); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		raw, err := game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			State, Error string
			Log          []struct{ Outcome, Detail string }
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatalf("status %s: %v", raw, err)
		}
		if status.State == "done" {
			mined := 0
			for _, entry := range status.Log {
				if entry.Outcome == "mined" {
					mined++
				}
			}
			if mined != 3 {
				t.Fatalf("expected wrecks and spaceship mined: %s", raw)
			}
			break
		}
		if status.State != "running" {
			t.Fatalf("salvage stopped: %s", raw)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if time.Now().After(deadline) {
		raw, _ := game.Call("plan_status", nil)
		t.Fatalf("salvage timed out: %s", raw)
	}
	carried, err := game.Call("carrying", nil)
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Carrying []struct {
			Name  string
			Count int
		}
	}
	if err := json.Unmarshal(carried, &inventory); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, stack := range inventory.Carrying {
		counts[stack.Name] += stack.Count
	}
	if counts["iron-plate"] != 2 || counts["copper-plate"] != 3 || counts["firearm-magazine"] != 8 {
		t.Fatalf("Crew did not carry wreck contents: %s", carried)
	}
	check, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local n=#s.find_entities_filtered{name={"crash-site-spaceship","crash-site-spaceship-wreck-big-1","crash-site-spaceship-wreck-medium-1"},area={{-20,-20},{20,20}}} rcon.print(n)`)
	if err != nil || !strings.Contains(check, "0") {
		t.Fatalf("wrecks remain: %s: %v", check, err)
	}
}

// This isolated harness enables Space Age; the shared integration helper
// deliberately enables base only. Neither harness touches the live campaign.
func hostSalvageWorld(t *testing.T) *Game {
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
	settings := filepath.Join(work, "map-gen-settings.json")
	if err := os.WriteFile(settings, []byte(`{"seed":20260912}`), 0o644); err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(work, "test.zip")
	create := exec.Command(factorio, "--create", save, "--config", config, "--mod-directory", mods,
		"--map-gen-settings", settings)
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
	t.Cleanup(func() { server.Process.Kill(); server.Wait() })
	client := waitForRCON(t, "127.0.0.1:"+port, "integration")
	t.Cleanup(func() { client.Close() })
	return &Game{client: client}
}
