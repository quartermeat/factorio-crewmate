package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Factorio's flow statistics call production "input" and consumption "output".
// Status must report them the right way round, as last-minute counts.
func TestIntegrationStatusReportsProductionTheRightWayRound(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	// Test setup only, in a throwaway world: record known flows.
	setup := `/sc local st=game.forces.player.get_item_production_statistics(game.surfaces.nauvis) ` +
		`st.on_flow("iron-plate", 7) st.on_flow("iron-ore", -7) rcon.print("ready")`
	if reply, err := game.client.Exec(setup); err != nil || !strings.Contains(reply, "ready") {
		t.Fatalf("fixture: %v %q", err, reply)
	}
	raw, err := game.Call("status", nil)
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		Produced []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"produced_last_minute"`
		Consumed []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"consumed_last_minute"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatalf("status: %v: %s", err, raw)
	}
	find := func(list []struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}, name string) int {
		for _, f := range list {
			if f.Name == name {
				return f.Count
			}
		}
		return 0
	}
	if find(status.Produced, "iron-plate") != 7 || find(status.Produced, "iron-ore") != 0 {
		t.Fatalf("produced wrong: %+v", status.Produced)
	}
	if find(status.Consumed, "iron-ore") != 7 || find(status.Consumed, "iron-plate") != 0 {
		t.Fatalf("consumed wrong: %+v", status.Consumed)
	}
}
