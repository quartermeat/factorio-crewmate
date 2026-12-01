package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLineUpkeepCompiles(t *testing.T) {
	all, err := LoadDirectives("../directives")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := all["line-upkeep"].CompileWith(Spot{}, nil, all)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, step := range compiled["steps"].([]map[string]any) {
		if step["do"] == "label" {
			name := step["name"].(string)
			if labels[name] {
				t.Fatalf("duplicate upkeep label %s", name)
			}
			labels[name] = true
		}
	}
	for _, name := range []string{"upkeep_loop", "upkeep_iron_smelt", "upkeep_copper_smelt", "upkeep_done"} {
		if !labels[name] {
			t.Fatalf("missing upkeep label %s", name)
		}
	}
}

// The fixture builds its own power and science line from a fresh world. The
// only machine damage below removes ore and fuel; it never grants items or
// creates a real machine for Crew.
func TestUpkeepIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player for _,n in ipairs{"automation","automation-science-pack","electronics","steam-power","electric-mining-drill"} do f.technologies[n].researched=true end game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "logistics"}); err != nil {
		t.Fatal(err)
	}
	d := &Daemon{Directives: "../directives"}
	deadline := time.Now().Add(60 * time.Minute)
	for _, name := range []string{"red-science-power", "red-science"} {
		upkeepRun(t, game, d, name, deadline)
	}

	// Delete only the copper tiles under Crew's old burner drill. Other copper
	// remains live for the electric replacement to mine.
	fixture, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player local picked=nil local removed=0 for _,drill in ipairs(s.find_entities_filtered{name="burner-mining-drill",force=f}) do local p=drill.position local area={{p.x-3.1,p.y-3.1},{p.x+3.1,p.y+3.1}} local ore=s.find_entities_filtered{name="copper-ore",area=area} if #ore>0 then picked={x=p.x,y=p.y} for _,tile in ipairs(ore) do tile.destroy() removed=removed+1 end break end end local packs=0 for _,a in ipairs(s.find_entities_filtered{type="assembling-machine",force=f}) do local r=a.get_recipe() if r and r.name=="automation-science-pack" then packs=packs+a.products_finished end end local stats=f.get_item_production_statistics(s) rcon.print(helpers.table_to_json{picked=picked,removed=removed,baseline=stats.get_input_count("copper-ore"),packs=packs})`)
	if err != nil {
		t.Fatal(err)
	}
	var damage struct {
		Picked   *struct{ X, Y float64 } `json:"picked"`
		Removed  int                     `json:"removed"`
		Baseline int                     `json:"baseline"`
		Packs    int                     `json:"packs"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(fixture)), &damage); err != nil {
		t.Fatalf("fixture %q: %v", fixture, err)
	}
	if damage.Picked == nil || damage.Removed == 0 {
		t.Fatalf("no copper burner drill to deplete: %s", fixture)
	}
	depleted := false
	for attempt := 0; attempt < 30; attempt++ {
		probe, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local n=0 for _,drill in ipairs(s.find_entities_filtered{name="burner-mining-drill",force=game.forces.player}) do if drill.status==defines.entity_status.no_minable_resources then n=n+1 end end rcon.print(n)`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(probe) != "0" {
			depleted = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !depleted {
		t.Fatal("damaged drill never reported no_minable_resources")
	}
	upkeepRun(t, game, d, "line-upkeep", deadline)

	var result struct {
		Old      int `json:"old"`
		Electric int `json:"electric"`
		Ore      int `json:"ore"`
		Powered  int `json:"powered"`
		Packs    int `json:"packs"`
	}
	for time.Now().Before(deadline) {
		probe, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player local p=` +
			"{x=" + strconv.FormatFloat(damage.Picked.X, 'f', -1, 64) + ",y=" + strconv.FormatFloat(damage.Picked.Y, 'f', -1, 64) + "} " +
			`local e=s.find_entities_filtered{name="electric-mining-drill",force=f,position=p,radius=256} local powered=0 for _,drill in ipairs(e) do if drill.electric_network_id then powered=powered+1 end end local packs=0 for _,a in ipairs(s.find_entities_filtered{type="assembling-machine",force=f}) do local r=a.get_recipe() if r and r.name=="automation-science-pack" then packs=packs+a.products_finished end end rcon.print(helpers.table_to_json{old=s.count_entities_filtered{name="burner-mining-drill",position=p,radius=0.35,force=f},electric=#e,ore=f.get_item_production_statistics(s).get_input_count("copper-ore"),powered=powered,packs=packs})`)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(probe)), &result); err != nil {
			t.Fatalf("probe %q: %v", probe, err)
		}
		if result.Old == 0 && result.Electric > 0 && result.Powered > 0 && result.Ore > damage.Baseline && result.Packs > damage.Packs {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if result.Old != 0 || result.Electric == 0 || result.Powered == 0 || result.Ore <= damage.Baseline || result.Packs <= damage.Packs {
		t.Fatalf("line did not resume after copper depletion: before=%+v after=%+v", damage, result)
	}

	// Starve the remaining burner drill without adding or removing any machine.
	starved, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player local found=false for _,drill in ipairs(s.find_entities_filtered{name="burner-mining-drill",force=f}) do local fuel=drill.get_fuel_inventory() if fuel then fuel.clear() found=true break end end rcon.print(tostring(found))`)
	if err != nil || !strings.Contains(starved, "true") {
		t.Fatalf("starve burner drill: %q %v", starved, err)
	}
	upkeepRun(t, game, d, "line-upkeep", deadline)
	fuelled, err := game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player local n=0 for _,drill in ipairs(s.find_entities_filtered{name="burner-mining-drill",force=f}) do local fuel=drill.get_fuel_inventory() if fuel then n=n+fuel.get_item_count("coal") end end rcon.print(n)`)
	if err != nil || strings.TrimSpace(fuelled) == "0" {
		t.Fatalf("burner drill stayed starved: %q %v", fuelled, err)
	}

	// A repeat run must leave the working replacement in place.
	upkeepRun(t, game, d, "line-upkeep", deadline)
	probe, err := game.client.Exec(`/sc local s=game.surfaces.nauvis rcon.print(s.count_entities_filtered{name="electric-mining-drill",force=game.forces.player})`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(probe) != strconv.Itoa(result.Electric) {
		t.Fatalf("repeat upkeep added a drill: %s", probe)
	}
}

func upkeepRun(t *testing.T, game *Game, d *Daemon, name string, deadline time.Time) {
	t.Helper()
	if err := d.start(game, name, nil, false); err != nil {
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
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatalf("status %s: %v", raw, err)
		}
		if status.Name != name {
			t.Fatalf("%s replaced by %s: %s", name, status.Name, raw)
		}
		if status.State == "done" {
			return
		}
		if status.State != "running" {
			t.Fatalf("%s stopped at %d/%d: %s", name, status.Step, status.Steps, status.Error)
		}
	}
	t.Fatalf("%s exceeded integration deadline", name)
}
