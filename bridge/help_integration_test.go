package main

import (
	"os"
	"strings"
	"testing"
)

func TestIntegrationCrewHelp(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("real Factorio fixture")
	}
	game := hostUnconfiguredTestWorld(t)
	for _, c := range []struct{ cmd, want string }{
		{"/help crew", "/crew help"}, {"/crew help text", "Jobs and inventory"},
		{"/crew help build", "/crew build stone-furnace 1"}, {"/agent help where", "/crew status"},
		{"/crew help brute pause", "Brute, pause"}, {"/crew help /epm", "coordinator"},
		{"/crew help Mate, deliver", "20 iron plates"}, {"/crew help Mate, fetch", "unit ID"},
		{"/crew help EPM, status", "ticket"}, {"/crew help Crew, status", "<name>, status"},
		{"/crew help unknown", "Unknown Crewmate topic"},
	} {
		reply, err := game.client.Exec(c.cmd)
		if err != nil || !strings.Contains(reply, c.want) {
			t.Errorf("%s: %q, %v", c.cmd, reply, err)
		}
	}
}
