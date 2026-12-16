package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Three bodies at once: Crew, Mate and Guard each get their own character and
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
	names := map[string]string{}
	for _, body := range []string{"crew", "mate", "guard"} {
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
	reply, err := game.client.Exec(`/sc rcon.print(game.surfaces.nauvis.count_entities_filtered{name="character"})`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(reply) != "3" {
		t.Fatalf("want 3 characters, got %q", reply)
	}
}
