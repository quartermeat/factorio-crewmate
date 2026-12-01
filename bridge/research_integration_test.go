package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type researchSnapshot struct {
	Current         any      `json:"current"`
	Queue           []string `json:"queue"`
	Progress        float64  `json:"progress"`
	Researched      []string `json:"researched"`
	ResearchableNow []struct {
		Name        string `json:"name"`
		UnitCount   any    `json:"unit_count"`
		Ingredients []struct {
			Name   string  `json:"name"`
			Amount float64 `json:"amount"`
		} `json:"ingredients"`
	} `json:"researchable_now"`
	QueueActions []struct {
		Tech   string `json:"tech"`
		Action string `json:"action"`
	} `json:"queue_actions"`
}

func TestResearchCampaignTools(t *testing.T) {
	want := map[string]string{"research_state": "research_state", "queue_research": "queue_research"}
	for _, tool := range tools() {
		if call, found := want[tool.Name]; found {
			if tool.Call != call {
				t.Fatalf("%s calls %s, want %s", tool.Name, tool.Call, call)
			}
			if tool.Name == "queue_research" {
				required := tool.InputSchema["required"].([]string)
				if len(required) != 1 || required[0] != "tech" {
					t.Fatalf("queue_research must require tech: %v", required)
				}
			}
			delete(want, tool.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing campaign tools: %v", want)
	}
}

func readResearchState(t *testing.T, game *Game) researchSnapshot {
	t.Helper()
	raw, err := game.Call("research_state", nil)
	if err != nil {
		t.Fatal(err)
	}
	var state researchSnapshot
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("research_state: %v: %s", err, raw)
	}
	if state.Queue == nil || state.Researched == nil || state.ResearchableNow == nil || state.QueueActions == nil {
		t.Fatalf("research lists must be arrays: %s", raw)
	}
	return state
}

func waitForResearch(t *testing.T, game *Game, name string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if slices.Contains(readResearchState(t, game).Researched, name) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("%s did not unlock through normal crafting", name)
}

// A new world begins before lab science exists. Crew earns the three crafting
// triggers with its ordinary jobs, then this opt-in call queues one lab technology.
func TestIntegrationQueueResearch(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1 to run against a real Factorio install")
	}
	game := hostTestWorld(t)
	// Check the raw remote reply too: Game.Call normalizes empty objects to
	// arrays, while this API promises actual JSON arrays at the Lua boundary.
	rawState := lua(t, game, `/sc rcon.print(remote.call("crewmate", "research_state"))`)
	if !strings.Contains(rawState, `"queue":[]`) || !strings.Contains(rawState, `"queue_actions":[]`) {
		t.Fatalf("raw research_state must serialize empty lists as arrays: %s", rawState)
	}
	initial := readResearchState(t, game)
	if len(initial.Queue) != 0 || slices.Contains(initial.Researched, "automation-science-pack") {
		t.Fatalf("expected fresh research state, got %+v", initial)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "automation-2"}); err == nil || !strings.Contains(err.Error(), "prerequisite") {
		t.Fatalf("locked technology must be refused with a prerequisite: %v", err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "steam-power"}); err == nil || !strings.Contains(err.Error(), "trigger") {
		t.Fatalf("trigger technology must be refused: %v", err)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "not-a-technology"}); err == nil || !strings.Contains(err.Error(), "no such technology") {
		t.Fatalf("unknown technology must be refused: %v", err)
	}
	if state := readResearchState(t, game); len(state.Queue) != 0 || len(state.QueueActions) != 0 {
		t.Fatalf("refusals changed research state: %+v", state)
	}

	if _, err := game.Call("spawn", map[string]any{"surface": "nauvis", "position": map[string]int{"x": 0, "y": 0}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		item  string
		count int
		tech  string
	}{
		{"iron-plate", 50, "steam-power"},
		{"copper-plate", 10, "electronics"},
		{"lab", 1, "automation-science-pack"},
	} {
		if _, err := game.Call("job_build", map[string]any{"item": step.item, "count": step.count}); err != nil {
			t.Fatalf("start fair-play %s: %v", step.item, err)
		}
		driveJob(t, game, 15*time.Minute)
		waitForResearch(t, game, step.tech)
	}

	state := readResearchState(t, game)
	var eligible bool
	for _, tech := range state.ResearchableNow {
		if tech.Name == "automation" {
			eligible = true
			if tech.UnitCount == nil || len(tech.Ingredients) != 1 || tech.Ingredients[0].Name != "automation-science-pack" {
				t.Fatalf("automation cost is incomplete: %+v", tech)
			}
		}
	}
	if !eligible {
		t.Fatal("automation should be researchable after crafting a lab")
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "automation"}); err != nil {
		t.Fatalf("queue researchable technology: %v", err)
	}
	state = readResearchState(t, game)
	if len(state.Queue) != 1 || state.Queue[0] != "automation" || len(state.QueueActions) != 1 || state.QueueActions[0].Tech != "automation" {
		t.Fatalf("expected one queued and logged technology: %+v", state)
	}
	if _, err := game.Call("queue_research", map[string]any{"tech": "automation"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("duplicate queue request must be refused: %v", err)
	}
	if _, err := game.Call("job_research", nil); err != nil {
		t.Fatalf("start science delivery: %v", err)
	}
	driveJob(t, game, 15*time.Minute)
	raw, err := game.Call("job_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	var job struct {
		State        string `json:"state"`
		LastResearch struct {
			Tech       string `json:"tech"`
			Researched bool   `json:"researched"`
			Outcome    string `json:"outcome"`
		} `json:"last_research"`
	}
	if err := json.Unmarshal(raw, &job); err != nil {
		t.Fatal(err)
	}
	if job.State != "idle" || job.LastResearch.Tech != "automation" || job.LastResearch.Researched || job.LastResearch.Outcome != "supplied" {
		t.Fatalf("delivered science in an unpowered lab must not claim research completion: %s", raw)
	}
}
