package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Four bodies at once: starting Brute twice creates one additional character with its own
// pockets, and an action on one does not touch the others.
func TestGuardBodyIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	for _, body := range []string{"crew", "mate", "guard"} {
		if _, err := game.Call("summon", map[string]any{"body": body}); err != nil {
			t.Fatalf("summon %s: %v", body, err)
		}
	}
	for _, method := range []string{"brute_status", "brute_start", "brute_start", "brute_stop"} {
		if _, err := game.Call(method, nil); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
	names := map[string]string{}
	for _, body := range []string{"crew", "mate", "guard", "brute"} {
		raw, err := game.Call("status", map[string]any{"body": body})
		if err != nil {
			t.Fatalf("status %s: %v", body, err)
		}
		var status struct {
			Body struct{ Name string }
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatalf("status %s %s: %v", body, raw, err)
		}
		if other, seen := names[status.Body.Name]; seen || status.Body.Name == "" {
			t.Fatalf("%s reports name %q, already used by %s", body, status.Body.Name, other)
		}
		names[status.Body.Name] = body
	}
	// A plan makes the body speak; that once failed for a name the voice did not know.
	if _, err := game.Call("run_plan", map[string]any{"body": "guard", "name": "guard-walk",
		"steps": []map[string]any{{"do": "goto_position", "x": 6, "y": 6, "within": 2}}}); err != nil {
		t.Fatalf("guard run_plan: %v", err)
	}
	for i := 0; i < 40; i++ {
		raw, err := game.Call("plan_status", map[string]any{"body": "guard"})
		if err != nil {
			t.Fatalf("guard plan_status: %v", err)
		}
		if strings.Contains(string(raw), `"failed"`) {
			t.Fatalf("guard plan failed: %s", raw)
		}
		if strings.Contains(string(raw), `"done"`) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	reply, err := game.client.Exec(`/sc rcon.print(game.surfaces.nauvis.count_entities_filtered{name="character"})`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(reply) != "4" {
		t.Fatalf("want 4 characters, got %q", reply)
	}
}
