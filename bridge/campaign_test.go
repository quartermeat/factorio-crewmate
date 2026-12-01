package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCampaignDoesNotClaimAnUnverifiedMilestone(t *testing.T) {
	milestone := campaignMilestone{Name: "coal by hand", Directive: "mine-coal", Item: "coal"}
	for _, example := range []struct {
		plan    campaignPlan
		current int
		want    string
	}{
		{campaignPlan{Name: "mine-coal", State: "running"}, 20, "running"},
		{campaignPlan{Name: "mine-coal", State: "done"}, 19, "need 20"},
		{campaignPlan{Name: "explore", State: "done"}, 20, "replaced"},
		{campaignPlan{Name: "mine-coal", State: "failed", Error: "out of reach"}, 20, "out of reach"},
		{campaignPlan{Name: "mine-coal", State: "done"}, 20, "complete"},
	} {
		complete, err := milestoneResult(milestone, example.plan, example.current, 20)
		switch example.want {
		case "complete":
			if !complete || err != nil {
				t.Fatalf("expected completion: %v %v", complete, err)
			}
		case "running":
			if complete || err != nil {
				t.Fatalf("expected in progress: %v %v", complete, err)
			}
		default:
			if complete || err == nil || !strings.Contains(err.Error(), example.want) {
				t.Fatalf("expected %q, got %v %v", example.want, complete, err)
			}
		}
	}
}

func TestCampaignStatusIsCompleteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "campaign-status.json")
	campaign := Campaign{StatusPath: path}
	if err := campaign.write(campaignStatus{State: "running", Completed: []string{"coal by hand"}, Current: 20}); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(contents), `"current": 20`) || !strings.Contains(string(contents), `"observed_at"`) {
		t.Fatalf("campaign status missing evidence: %s %v", contents, err)
	}
}

func TestCampaignResumeGuards(t *testing.T) {
	data := t.TempDir()
	save := filepath.Join(data, "sessions", "s1", "world.zip")
	if err := os.MkdirAll(filepath.Dir(save), 0o755); err != nil {
		t.Fatal(err)
	}
	status := filepath.Join(data, "campaign-status.json")
	write := func(state string) {
		if err := os.WriteFile(status, []byte(`{"state":"`+state+`","completed":["a"],"game_tick":10}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkCampaignResume(data, save); err == nil {
		t.Fatal("resumed without a previous status")
	}
	write("running")
	if err := checkCampaignResume(data, save); err == nil {
		t.Fatal("resumed an unverified bootstrap")
	}
	write("bootstrap-complete")
	if err := checkCampaignResume(data, save); err != nil {
		t.Fatalf("refused a verified campaign: %v", err)
	}
	if err := checkCampaignResume(data, filepath.Join(t.TempDir(), "world.zip")); err == nil {
		t.Fatal("resumed a save from outside the campaign sessions")
	}
	if err := checkCampaignResume(data, ""); err == nil {
		t.Fatal("resumed without a save")
	}
}
