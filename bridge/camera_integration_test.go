package main

import (
	"os"
	"strings"
	"testing"
)

// A headless test world has no connected client, so following itself is
// verified on the live viewer. This checks the remote calls load and validate.
func TestIntegrationCameraCallsValidate(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	for _, c := range []struct {
		name string
		arg  map[string]any
		want string
	}{
		{"camera_follow", map[string]any{}, "player name is required"},
		{"camera_follow", map[string]any{"player": "nobody-here"}, "unknown player"},
		{"camera_stop", map[string]any{"player": "nobody-here"}, "unknown player"},
		{"camera_status", map[string]any{}, "player name is required"},
		{"camera_navigate", map[string]any{}, "player name is required"},
		{"camera_navigate", map[string]any{"player": "nobody-here", "dx": 1}, "spectator camera required"},
		{"camera_next", map[string]any{}, "player name is required"},
		{"camera_next", map[string]any{"player": "nobody-here"}, "unknown player"},
		{"camera_follow", map[string]any{"player": "nobody-here", "target": "mate"}, "unknown player"},
	} {
		raw, err := game.Call(c.name, c.arg)
		if err == nil && !strings.Contains(string(raw), c.want) {
			t.Fatalf("%s %v: want error %q, got %s", c.name, c.arg, c.want, raw)
		}
		if err != nil && !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s %v: want error %q, got %v", c.name, c.arg, c.want, err)
		}
	}
}
