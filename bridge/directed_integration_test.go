package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A small, flat, controlled site with every starting material a few tiles from
// the origin. Only fixtures create things here; the crewmate itself must mine,
// smelt, craft and place.
const directedSite = `local s=game.surfaces.nauvis local f=game.forces.player ` +
	`for _, e in pairs(s.find_entities_filtered{area={{-20,-20},{20,20}}}) do if e.type ~= "character" then e.destroy() end end ` +
	`local tiles={} for x=-20,20 do for y=-20,20 do tiles[#tiles+1]={name="grass-1",position={x,y}} end end s.set_tiles(tiles) ` +
	`for i,name in ipairs({"stone","coal","iron-ore","copper-ore"}) do s.create_entity{name=name,position={i*3,8},amount=10000} end ` +
	`f.cancel_current_research() ` +
	`local b=s.find_entities_filtered{name="character"}[1] b.get_main_inventory().clear() `

// Do what the bridge daemon does -- compile and start whatever directive the mod
// asks for -- until the job the player gave is over. Returns the directives it
// asked for, in order.
func driveJob(t *testing.T, game *Game, limit time.Duration) []string {
	t.Helper()
	daemon := &Daemon{Directives: "../directives"}
	var asked []string
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		raw, err := game.Call("take_requests", nil)
		if err != nil {
			t.Fatal(err)
		}
		var pending struct {
			Requests []struct {
				Directive  string         `json:"directive"`
				Parameters map[string]any `json:"parameters"`
			} `json:"requests"`
		}
		if err := json.Unmarshal(raw, &pending); err != nil {
			t.Fatal(err)
		}
		for _, request := range pending.Requests {
			t.Logf("job asked for %s %v", request.Directive, request.Parameters)
			asked = append(asked, request.Directive)
			if err := daemon.start(game, request.Directive, request.Parameters, false); err != nil {
				t.Fatalf("%s could not start: %v", request.Directive, err)
			}
		}
		raw, err = game.Call("plan_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var plan struct{ State, Error string }
		if err := json.Unmarshal(raw, &plan); err != nil {
			t.Fatal(err)
		}
		if plan.State == "failed" {
			t.Fatalf("a directive failed: %s (asked for %v)", raw, asked)
		}
		raw, err = game.Call("job_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"idle"`) {
			return asked
		}
		time.Sleep(200 * time.Millisecond)
	}
	status, _ := game.Call("job_status", nil)
	t.Fatalf("the job did not finish in %v: %s (asked for %v)", limit, status, asked)
	return asked
}

func lua(t *testing.T, game *Game, command string) string {
	t.Helper()
	reply, err := game.client.Exec(command)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(reply)
}

// "Make me a belt" with an empty pocketbook: the inputs have to be dug up,
// the plates smelted, the rest crafted by hand, and the result put down -- without
// opening the player's chest sitting right there.
func TestIntegrationBuildMinesSmeltsCraftsAndPlaces(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	setup := `/sc ` + directedSite +
		`b.insert{name="iron-plate",count=1} ` + // carried, so it must be counted and not re-smelted
		`local c=s.create_entity{name="wooden-chest",position={-4.5,-4.5},force=f} ` +
		`c.insert{name="iron-plate",count=100} c.insert{name="copper-plate",count=100} ` +
		`game.speed=20 rcon.print("ready")`
	if reply := lua(t, game, setup); !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %q", reply)
	}

	// Refusals come first, are exact, and start nothing.
	for item, want := range map[string]string{
		"oil-refinery":  "oil-processing", // locked: name the technology
		"iron-ore":      "iron-ore",       // not a recipe at all
		"no-such-thing": "no-such-thing",
	} {
		_, err := game.Call("job_build", map[string]any{"item": item, "count": 1})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("building %s should be refused naming %q, got %v", item, want, err)
		}
	}
	if raw, _ := game.Call("take_requests", nil); strings.Contains(string(raw), "directive") {
		t.Fatalf("a refused request still queued work: %s", raw)
	}

	if _, err := game.Call("job_build", map[string]any{"item": "transport-belt", "count": 1, "player": "tester"}); err != nil {
		t.Fatalf("job_build: %v", err)
	}
	asked := driveJob(t, game, 6*time.Minute)
	if len(asked) == 0 || !strings.Contains(strings.Join(asked, ","), "smelt") || asked[len(asked)-1] != "build" {
		t.Fatalf("a belt needs plates, so: smelt, then build; got %v", asked)
	}

	result := lua(t, game, `/sc local s=game.surfaces.nauvis local f=game.forces.player `+
		`local c=s.find_entities_filtered{name="wooden-chest",force=f}[1] `+
		`rcon.print(s.count_entities_filtered{name="transport-belt",force=f} .. ":" .. c.get_item_count("iron-plate") .. ":" .. c.get_item_count("copper-plate"))`)
	if result != "1:100:100" {
		t.Fatalf("want one placed belt and the player's chest untouched (1:100:100), got %s", result)
	}

	// More than one, and an item that needs digging but no plates.
	before, _ := strconv.Atoi(lua(t, game, `/sc rcon.print(game.surfaces.nauvis.count_entities_filtered{name="stone-furnace",force=game.forces.player})`))
	if _, err := game.Call("job_build", map[string]any{"item": "stone-furnace", "count": 3}); err != nil {
		t.Fatal(err)
	}
	driveJob(t, game, 3*time.Minute)
	after, _ := strconv.Atoi(lua(t, game, `/sc rcon.print(game.surfaces.nauvis.count_entities_filtered{name="stone-furnace",force=game.forces.player})`))
	if after-before != 3 {
		t.Fatalf("asked for three furnaces, %d appeared", after-before)
	}
}

// "Get the next research going": take what the player queued, make its science
// from raw materials, carry it to the lab -- and never touch the queue.
func TestIntegrationResearchCarriesScienceToTheLab(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	if reply := lua(t, game, `/sc `+directedSite+`game.speed=20 rcon.print("ready")`); !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %q", reply)
	}

	// Nothing queued: say so, and wait.
	if _, err := game.Call("job_research", nil); err == nil || !strings.Contains(err.Error(), "Nothing is queued") {
		t.Fatalf("with nothing queued it must say so: %v", err)
	}
	if queue := lua(t, game, `/sc rcon.print(#game.forces.player.research_queue)`); queue != "0" {
		t.Fatalf("an empty queue was added to: %s", queue)
	}

	// In 2.1 the first three technologies unlock through crafting triggers.
	// Complete those fixture prerequisites so a red-science technology can queue.
	if reply := lua(t, game, `/sc game.forces.player.technologies["automation-science-pack"].research_recursive() rcon.print("unlocked")`); !strings.Contains(reply, "unlocked") {
		t.Fatalf("fixture prerequisites: %q", reply)
	}
	// The player queues the cheapest red-science-only technology there is.
	queued := lua(t, game, `/sc local f=game.forces.player local best, units `+
		`for _,t in pairs(f.technologies) do `+
		`if not t.researched and t.enabled and not t.prototype.research_trigger then `+
		`local only, n = true, 0 for _,i in pairs(t.research_unit_ingredients) do n=n+1 if i.name ~= "automation-science-pack" then only=false end end `+
		`local ready = true for _,p in pairs(t.prerequisites) do if not p.researched then ready=false end end `+
		`if only and n==1 and ready and (not units or t.research_unit_count < units) then best, units = t, t.research_unit_count end end end `+
		`rcon.print((best and f.add_research(best)) and (best.name .. ":" .. units) or "none")`)
	name, unitsText, found := strings.Cut(queued, ":")
	units, _ := strconv.Atoi(unitsText)
	if !found || name == "none" || units == 0 {
		t.Fatalf("fixture could not queue a red-science technology: %q", queued)
	}
	t.Logf("queued %s (%d units)", name, units)

	// Queued but no lab: say so, and wait.
	if _, err := game.Call("job_research", nil); err == nil || !strings.Contains(err.Error(), "no lab") {
		t.Fatalf("with no lab it must say so: %v", err)
	}

	// An unpowered lab: it holds what it is given, so the delivery is visible.
	lua(t, game, `/sc game.surfaces.nauvis.create_entity{name="lab",position={-8.5,-8.5},force=game.forces.player} rcon.print("lab")`)
	if _, err := game.Call("job_research", map[string]any{"player": "tester"}); err != nil {
		t.Fatalf("job_research: %v", err)
	}
	asked := driveJob(t, game, 8*time.Minute)
	if len(asked) == 0 || asked[len(asked)-1] != "deliver" || !strings.Contains(strings.Join(asked, ","), "make") {
		t.Fatalf("expected the science made and then carried over: %v", asked)
	}

	stocked, _ := strconv.Atoi(lua(t, game, `/sc rcon.print(game.surfaces.nauvis.find_entities_filtered{name="lab"}[1]`+
		`.get_inventory(defines.inventory.lab_input).get_item_count("automation-science-pack"))`))
	if stocked < units {
		t.Fatalf("the lab holds %d packs; %s needs %d", stocked, name, units)
	}
	// The queue is exactly what the player left.
	if queue := lua(t, game, `/sc local q=game.forces.player.research_queue rcon.print(#q .. ":" .. q[1].name)`); queue != "1:"+name {
		t.Fatalf("the research queue changed: %s", queue)
	}
}

// /crew stop interrupts a job mid-way and leaves the crewmate idle.
func TestIntegrationStopInterruptsAJobAndLeavesItIdle(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	if reply := lua(t, game, `/sc `+directedSite+`game.speed=1 rcon.print("ready")`); !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %q", reply)
	}
	if _, err := game.Call("job_build", map[string]any{"item": "stone-furnace", "count": 20}); err != nil {
		t.Fatal(err)
	}
	// Let the bridge's part happen so a plan is genuinely running.
	daemon := &Daemon{Directives: "../directives"}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ := game.Call("take_requests", nil)
		var pending struct {
			Requests []struct {
				Directive  string         `json:"directive"`
				Parameters map[string]any `json:"parameters"`
			} `json:"requests"`
		}
		json.Unmarshal(raw, &pending)
		for _, request := range pending.Requests {
			if err := daemon.start(game, request.Directive, request.Parameters, false); err != nil {
				t.Fatal(err)
			}
		}
		if len(pending.Requests) > 0 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(2 * time.Second)

	if _, err := game.Call("job_stop", nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if raw, _ := game.Call("job_status", nil); !strings.Contains(string(raw), `"idle"`) {
		t.Fatalf("a stopped job is still a job: %s", raw)
	}
	raw, _ := game.Call("plan_status", nil)
	if strings.Contains(string(raw), `"running"`) {
		t.Fatalf("a stopped job left its directive running: %s", raw)
	}
	// Idle means it stays that way: nothing else gets queued behind the stop.
	time.Sleep(3 * time.Second)
	if raw, _ := game.Call("take_requests", nil); strings.Contains(string(raw), "directive") {
		t.Fatalf("work was queued after stop: %s", raw)
	}
}
