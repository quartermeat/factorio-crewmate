package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Summoning needs no personality. A class is flavour and voice; choosing one is
// allowed, and a bad choice is still refused as a whole.
func TestIntegrationSummonNeedsNoPersonality(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorld(t)

	// Nothing chosen, nothing loaded: both summon paths still bring a body.
	if _, err := game.Call("summon", nil); err != nil {
		t.Fatalf("summon with no personality must work: %v", err)
	}
	status, err := game.Call("status", nil)
	if err != nil || strings.Contains(string(status), `"missing":true`) {
		t.Fatalf("Crew should have a body: %s %v", status, err)
	}
	if _, err := game.Call("spawn", nil); err != nil {
		t.Fatalf("spawn with no personality must work: %v", err)
	}

	if _, err := game.Call("set_personalities", map[string]any{"personalities": []map[string]string{
		{"name": "sparks"}, {"name": "scout"},
	}}); err != nil {
		t.Fatal(err)
	}
	// A class named at summon is accepted, alone or as a pair...
	if _, err := game.Call("summon", map[string]any{"primary": "sparks"}); err != nil {
		t.Fatalf("primary alone must summon: %v", err)
	}
	if _, err := game.Call("summon", map[string]any{"primary": "sparks", "secondary": "scout"}); err != nil {
		t.Fatalf("a pair must summon: %v", err)
	}
	// ...but a malformed choice is refused whole and changes nothing.
	for _, pair := range []map[string]string{
		{"secondary": "scout"},
		{"primary": "scout", "secondary": "missing"},
		{"primary": "scout", "secondary": "scout"},
	} {
		for _, function := range []string{"summon", "spawn", "personality"} {
			if _, err := game.Call(function, pair); err == nil {
				t.Fatalf("%s should reject %v", function, pair)
			}
		}
	}
	state, err := game.Call("personality", nil)
	var selected struct{ Primary, Secondary string }
	if err != nil || json.Unmarshal(state, &selected) != nil || selected.Primary != "sparks" || selected.Secondary != "scout" {
		t.Fatalf("a refused choice changed the pair: %s %v", state, err)
	}
}

// After a summon the crewmate does nothing by itself: no directive requested, no
// plan, no walking off, and the player's research queue exactly as it was --
// even with a class chosen whose whole nature is to go and do things.
func TestIntegrationSummonedCrewmateWaitsForDirection(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorld(t)

	people, err := LoadPersonalities("../personalities")
	if err != nil {
		t.Fatal(err)
	}
	crew := make([]*Personality, 0, len(people))
	for _, person := range people {
		crew = append(crew, person)
	}
	if _, err := game.Call("set_personalities", map[string]any{"personalities": crew}); err != nil {
		t.Fatal(err)
	}
	// An empty queue and no coal in the pockets are exactly what used to make
	// Sparks queue research and fetch coal on its own.
	if reply, err := game.client.Exec(`/sc game.forces.player.cancel_current_research() ` +
		`game.forces.player.technologies["automation-science-pack"].research_recursive() game.speed=20 rcon.print("ready")`); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	if _, err := game.Call("summon", map[string]any{"primary": "sparks", "secondary": "scout"}); err != nil {
		t.Fatal(err)
	}

	position := func() (float64, float64) {
		raw, err := game.Call("status", nil)
		if err != nil {
			t.Fatal(err)
		}
		var status struct {
			Body struct{ Position struct{ X, Y float64 } }
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		return status.Body.Position.X, status.Body.Position.Y
	}
	x0, y0 := position()

	// Several minutes of game time at speed 20, well past every standing-order and
	// research-steering interval the classes have.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		raw, err := game.Call("take_requests", nil)
		if err != nil {
			t.Fatal(err)
		}
		var pending struct {
			Requests []struct{ Directive string } `json:"requests"`
		}
		if err := json.Unmarshal(raw, &pending); err != nil {
			t.Fatal(err)
		}
		if len(pending.Requests) != 0 {
			t.Fatalf("an idle crewmate volunteered work: %s", raw)
		}
	}

	raw, err := game.Call("plan_status", nil)
	if err != nil || !strings.Contains(string(raw), `"idle"`) {
		t.Fatalf("an idle crewmate started a plan: %s %v", raw, err)
	}
	queue, err := game.client.Exec(`/sc local f=game.forces.player rcon.print(#f.research_queue .. ":" .. tostring(f.current_research))`)
	if err != nil || strings.TrimSpace(queue) != "0:nil" {
		t.Fatalf("an idle crewmate touched the research queue: %q %v", queue, err)
	}
	if x, y := position(); (x-x0)*(x-x0)+(y-y0)*(y-y0) > 1 {
		t.Fatalf("an idle crewmate wandered from %.1f,%.1f to %.1f,%.1f", x0, y0, x, y)
	}
	auto, err := game.Call("auto", nil)
	if err != nil || !strings.Contains(string(auto), `"auto":false`) {
		t.Fatalf("automatic work must be off by default: %s %v", auto, err)
	}

	// Opting in is explicit, and is the only thing that brings the old
	// behaviour back.
	if _, err := game.Call("auto", map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		out, err := game.client.Exec(`/sc rcon.print(tostring(game.forces.player.current_research and game.forces.player.current_research.name))`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(out) != "nil" {
			return
		}
	}
	t.Fatal("with auto on, sparks should have chosen research")
}
