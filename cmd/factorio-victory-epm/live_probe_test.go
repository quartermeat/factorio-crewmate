package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLiveProbe(t *testing.T) {
	if os.Getenv("VICTORY_LIVE") == "" {
		t.Skip("set VICTORY_LIVE=1 to probe the live campaign read-only")
	}
	cfg := defaults()
	cfg.Bridge = filepath.Join(cfg.Campaign, "crewmate")
	b := &bridgeClient{cfg: cfg}
	p, err := b.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", p)
	s := &supervisor{cfg: cfg, game: b}
	o, err := s.readGame(context.Background(), campaignObservation{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tick=%d job=%+v plan=%s/%s inv=%d", o.Game.Tick, o.Job, o.Plan.Name, o.Plan.State, len(o.Game.Body.Inventory))
}

func TestLiveDecide(t *testing.T) {
	if os.Getenv("VICTORY_LIVE") == "" {
		t.Skip("set VICTORY_LIVE=1")
	}
	cfg := defaults()
	cfg.Bridge = filepath.Join(cfg.Campaign, "crewmate")
	s := &supervisor{cfg: cfg, game: &bridgeClient{cfg: cfg}}
	camp := campaignObservation{State: "blocked", Milestone: "iron plates from a furnace", Error: "iron plates from a furnace exceeded 15 minutes; plan left in game for inspection"}
	o, err := s.readGame(context.Background(), camp)
	if err != nil {
		t.Fatal(err)
	}
	o.BootstrapBlocked = true
	d, err := (&claudeClient{binary: cfg.Claude}).Decide(context.Background(), o)
	t.Logf("decision=%+v err=%v valid=%v", d, err, validateDecision(d, o))
}
