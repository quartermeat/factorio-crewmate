package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Research must never wait for a human: with the autopilot on and nothing
// queued, the force starts researching the cheapest goal-path technology.
func TestIntegrationResearchAutopilotQueuesWithoutHelp(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	raw, err := game.Call("research_auto", map[string]any{"on": true})
	if err != nil {
		t.Fatal(err)
	}
	// Fresh world: only trigger technologies are available, so nothing is picked.
	var st struct {
		On      bool `json:"on"`
		Next    any  `json:"next"`
		Current any  `json:"current"`
		Last    any  `json:"last"`
	}
	if err := json.Unmarshal(raw, &st); err != nil || !st.On || st.Next != false {
		t.Fatalf("fresh world status: %v %s", err, raw)
	}
	// TEST SETUP ONLY, in a throwaway world: complete the craft-trigger techs.
	setup := `/sc local f=game.forces.player for _,n in pairs{"steam-power","electronics","automation-science-pack"} do f.technologies[n].researched=true end rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		raw, err = game.Call("research_auto_status", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		if cur, ok := st.Current.(string); ok && cur != "" {
			t.Logf("autopilot started %s: %s", cur, raw)
			if cur == "stone-wall" || cur == "military" || cur == "gun-turret" {
				t.Fatalf("autopilot picked defense before the economy: %s", cur)
			}
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("autopilot never started research: %s", raw)
}
