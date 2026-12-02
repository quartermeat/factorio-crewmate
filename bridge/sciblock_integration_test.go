package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"io"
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
	// A blueprint can be encoded with overlapping entities. The site fit check
	// tests each piece against the world, so reject an internal collision here.
	encoded := all["science-block"].Blueprint
	packed, err := base64.StdEncoding.DecodeString(encoded[1:])
	if err != nil {
		t.Fatalf("decode factory blueprint: %v", err)
	}
	reader, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatalf("inflate factory blueprint: %v", err)
	}
	plain, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		t.Fatalf("read factory blueprint: %v", err)
	}
	var factory struct {
		Blueprint struct {
			Entities []struct {
				Name     string                 `json:"name"`
				Position struct{ X, Y float64 } `json:"position"`
			} `json:"entities"`
		} `json:"blueprint"`
	}
	if err := json.Unmarshal(plain, &factory); err != nil {
		t.Fatalf("parse factory blueprint: %v", err)
	}
	occupied := map[[2]float64]string{}
	for _, entity := range factory.Blueprint.Entities {
		key := [2]float64{entity.Position.X, entity.Position.Y}
		if prior := occupied[key]; prior != "" {
			t.Fatalf("factory blueprint overlaps %s and %s at %.1f,%.1f", prior, entity.Name, key[0], key[1])
		}
		occupied[key] = entity.Name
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
		return step["do"] == "check_production" && step["item"] == "logistic-science-pack" &&
			step["prerequisite_at"] == "assembling-machine-1_5" && step["prerequisite_item"] == "copper-plate"
	}) {
		t.Fatal("green science has no early copper-cable feed check")
	}
	if !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "find_resource" && step["resource"] == "copper-ore" && step["near"] == "block_iron_centre"
	}) || !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "find_site" && step["what"] == "factory" && step["near"] == "block_iron_centre" && step["between"] == "block_copper_centre"
	}) {
		t.Fatal("science block does not pair nearby ore patches and site between them")
	}
	for _, step := range steps {
		if step["do"] == "mine" && step["resource"] == "coal" {
			if amount, ok := step["amount"].(float64); ok && amount > 300 {
				t.Fatalf("unbounded hand coal mining: %.0f", amount)
			}
		}
	}
	if !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "resume_stage" && step["stage"] == "marked" && step["to"] == "after_marked"
	}) || !slices.ContainsFunc(steps, func(step map[string]any) bool {
		return step["do"] == "checkpoint" && step["stage"] == "marked" && step["save_marks"] == true
	}) {
		t.Fatal("science block cannot resume the marked construction stage with its layout marks")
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
	runSciBlock(t, false)
}

// Build an earlier science line first so the new ore links encounter real belts,
// poles and furnaces. The world still starts empty and receives no items.
func TestBlockRouteIntegration(t *testing.T) {
	runSciBlock(t, true)
}

func runSciBlock(t *testing.T, crowded bool) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	game := hostRedScienceWorld(t)
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatal(err)
	}
	setup := `/sc local f=game.forces.player ` +
		`for _,name in ipairs{"automation","automation-science-pack","logistics","electronics","steam-power","logistic-science-pack","electric-mining-drill"} do f.technologies[name].researched=true end ` +
		`game.speed=20 rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("research setup: %q %v", reply, err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "logistics-2"}); err != nil {
		t.Fatalf("queue red and green research: %v", err)
	}
	deadline := time.Now().Add(90 * time.Minute)
	daemon := &Daemon{Directives: "../directives"}
	sequence := []string{"red-science-power", "science-block"}
	if crowded {
		sequence = []string{"red-science-power", "red-science", "science-block"}
	}
	for _, name := range sequence {
		if err := daemon.start(game, name, nil, false); err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		restarted, resumed := false, false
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
					if entry.Outcome == "resumed" && entry.Detail == "marked" {
						resumed = true
					}
					if crowded && !restarted && entry.Outcome == "checkpoint" && entry.Detail == "marked" {
						if err := daemon.start(game, name, nil, false); err != nil {
							t.Fatalf("rerun science block: %v", err)
						}
						restarted = true
						break
					}
					if entry.Outcome == "verified" {
						for _, pack := range []string{"automation-science-pack", "logistic-science-pack"} {
							if strings.Contains(entry.Detail, pack) {
								verified[pack] = true
							}
						}
					}
				}
				if restarted && len(verified) == 0 {
					// Let the new plan report its own progress on the next poll.
					continue
				}
				if verified["automation-science-pack"] && verified["logistic-science-pack"] {
					break
				}
			}
			if status.State != "running" {
				if name == "science-block" {
					dump, dumpErr := scienceBlockMachineDump(game)
					t.Fatalf("%s stopped at %d/%d: %s; machines=%s; dump error=%v; status=%s", name, status.Step, status.Steps, status.Error, dump, dumpErr, raw)
				}
				t.Fatalf("%s stopped at %d/%d: %s; status=%s", name, status.Step, status.Steps, status.Error, raw)
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("%s exceeded 90 minutes", name)
		}
		if crowded && name == "science-block" && !restarted {
			t.Fatal("science block never reached a marked-stage rerun")
		}
		if crowded && name == "science-block" && !resumed {
			t.Fatal("science block did not resume its marked construction stage")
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

// Include the production chain in a host failure, while the test world still
// exists. The pickup and drop positions are game-provided so their direction
// convention cannot be accidentally inverted by the diagnostic itself.
func scienceBlockMachineDump(game *Game) (string, error) {
	return game.client.Exec(`/sc local s=game.surfaces.nauvis local f=game.forces.player local out={assemblers={},inserters={},copper_drills={},furnaces={},undergrounds={}} ` +
		`local names={} for name,id in pairs(defines.entity_status) do names[id]=name end ` +
		`local function contents(inv) return inv and inv.get_contents() or {} end ` +
		`local function target(p) local found={} for _,e in ipairs(s.find_entities_filtered{position=p,force=f}) do ` +
		`local v={name=e.name,position=e.position} if e.type=="transport-belt" or e.type=="underground-belt" then ` +
		`v.lines={e.get_transport_line(1).get_contents(),e.get_transport_line(2).get_contents()} end ` +
		`if e.type=="assembling-machine" then local r=e.get_recipe() v.recipe=r and r.name or "" end ` +
		`found[#found+1]=v end return found end ` +
		`for _,e in ipairs(s.find_entities_filtered{name="assembling-machine-1",force=f}) do local r=e.get_recipe() ` +
		`out.assemblers[#out.assemblers+1]={position=e.position,recipe=r and r.name or "",status=names[e.status] or tostring(e.status),` +
		`energy=e.energy,products_finished=e.products_finished,input=contents(e.get_inventory((defines.inventory.crafter_input or defines.inventory.assembling_machine_input))),output=contents(e.get_output_inventory())} end ` +
		`for _,e in ipairs(s.find_entities_filtered{name="electric-mining-drill",force=f}) do if s.count_entities_filtered{name="copper-ore",area=e.bounding_box}>0 then ` +
		`out.copper_drills[#out.copper_drills+1]={position=e.position,status=names[e.status] or tostring(e.status),energy=e.energy,drop=e.drop_position,drop_targets=target(e.drop_position)} end end ` +
		`for _,e in ipairs(s.find_entities_filtered{name="stone-furnace",force=f}) do out.furnaces[#out.furnaces+1]={position=e.position,` +
		`status=names[e.status] or tostring(e.status),source=contents(e.get_inventory(defines.inventory.furnace_source)),result=contents(e.get_inventory(defines.inventory.furnace_result))} end ` +
		`for _,e in ipairs(s.find_entities_filtered{name="underground-belt",force=f}) do out.undergrounds[#out.undergrounds+1]={position=e.position,` +
		`direction=e.direction,kind=e.belt_to_ground_type,lines={e.get_transport_line(1).get_contents(),e.get_transport_line(2).get_contents()}} end ` +
		`for _,e in ipairs(s.find_entities_filtered{name="inserter",force=f}) do ` +
		`out.inserters[#out.inserters+1]={position=e.position,direction=e.direction,status=names[e.status] or tostring(e.status),` +
		`held=e.held_stack.valid_for_read and e.held_stack.name or "",pickup=e.pickup_position,drop=e.drop_position,` +
		`pickup_targets=target(e.pickup_position),drop_targets=target(e.drop_position)} end ` +
		`rcon.print(helpers.table_to_json(out))`)
}
