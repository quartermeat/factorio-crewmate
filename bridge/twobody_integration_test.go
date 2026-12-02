package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

type bodyCapture struct{ command string }

func (c *bodyCapture) Exec(command string) (string, error) {
	c.command = command
	return `{"ok":true,"result":{"requests":[]}}`, nil
}

func TestBodyConsoleRoutesMate(t *testing.T) {
	capture := &bodyCapture{}
	game := &Game{client: &bodyConsole{inner: capture}}
	if _, err := game.Call("take_requests", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(capture.command, "a.body='mate'") ||
		!strings.Contains(capture.command, "helpers.json_to_table('null')") ||
		!strings.HasSuffix(capture.command, "end)()))") {
		t.Fatalf("Mate request was not routed: %s", capture.command)
	}
}

// Two independent scripted runners must make progress in the same fresh world.
func TestTwoBodyIntegration(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostUnconfiguredTestWorldWithMap(t, `{"seed":20260912,"peaceful_mode":true}`)
	for _, name := range []string{"crew", "mate"} {
		if _, err := game.Call("summon", map[string]any{"body": name}); err != nil {
			t.Fatalf("summon %s: %v", name, err)
		}
	}
	jobs := []struct{ body, name, resource string }{
		{"crew", "crew-stone", "stone"},
		{"mate", "mate-coal", "coal"},
	}
	for _, job := range jobs {
		plan := map[string]any{"body": job.body, "name": job.name,
			"steps": []map[string]any{{"do": "mine", "resource": job.resource,
				"item": job.resource, "amount": 3, "radius": 320}}}
		if _, err := game.Call("run_plan", plan); err != nil {
			t.Fatalf("start %s: %v", job.body, err)
		}
	}
	finished := map[string]bool{}
	deadline := time.Now().Add(8 * time.Minute)
	for time.Now().Before(deadline) && len(finished) < len(jobs) {
		for _, job := range jobs {
			if finished[job.body] {
				continue
			}
			raw, err := game.Call("plan_status", map[string]any{"body": job.body})
			if err != nil {
				t.Fatal(err)
			}
			var status struct {
				Name, State, Error string
				Log                []json.RawMessage
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatal(err)
			}
			if status.Name != job.name {
				t.Fatalf("%s plan crossed body boundary: %s", job.body, raw)
			}
			if status.State == "failed" {
				t.Fatalf("%s failed: %s", job.body, status.Error)
			}
			if status.State == "done" {
				finished[job.body] = true
			}
		}
		time.Sleep(time.Second)
	}
	if len(finished) != len(jobs) {
		t.Fatalf("both bodies did not finish: %v", finished)
	}
	for _, job := range jobs {
		raw, err := game.Call("carrying", map[string]any{"body": job.body})
		if err != nil {
			t.Fatal(err)
		}
		var carried struct {
			Carrying []struct {
				Name  string
				Count int
			}
		}
		if err := json.Unmarshal(raw, &carried); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, item := range carried.Carrying {
			if item.Name == job.resource {
				count += item.Count
			}
		}
		if count < 3 {
			t.Fatalf("%s made no mining progress: %s", job.body, raw)
		}
	}
}
