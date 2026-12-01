package main

import (
	"fmt"
	"math"
	"time"
)

const researchWindow = 6 * time.Hour

type researchStatus struct {
	Name        string  `json:"name"`
	ProgressPct float64 `json:"progress_pct"`
}

type techSample struct {
	At    time.Time `json:"at"`
	Count int       `json:"count"`
}

// Persisted with status.json so restarts preserve both the pace window and
// the active work's no-progress deadline.
type progressWatch struct {
	Key              string         `json:"key"`
	PlanRun          string         `json:"plan_run,omitempty"`
	MaxStep          int            `json:"max_step"`
	Inventory        map[string]int `json:"inventory,omitempty"`
	Placed           map[string]int `json:"placed,omitempty"`
	ResearchName     string         `json:"research_name,omitempty"`
	ResearchProgress float64        `json:"research_progress,omitempty"`
	Techs            int            `json:"techs"`
	LastAt           time.Time      `json:"last_at"`
}

func (s *supervisor) stallWindow() time.Duration {
	if s.cfg.StallWindow > 0 {
		return s.cfg.StallWindow
	}
	return 15 * time.Minute
}

func planRun(o observation) string {
	if o.Plan.State != "running" {
		return ""
	}
	if o.Plan.Elapsed > 0 {
		return fmt.Sprintf("%s@%d", o.Plan.Name, o.Game.Tick-o.Plan.Elapsed)
	}
	return o.Plan.Name
}

func actionWatchKey(fingerprint string, p *pendingAction) string {
	return fmt.Sprintf("action:%s:%d:%s", fingerprint, p.Tick, p.PreparedAt.Format(time.RFC3339Nano))
}

func (s *supervisor) watchProgress(key string, o observation, target string) bool {
	now := s.now().UTC()
	w := s.state.Progress
	if w == nil || w.Key != key {
		w = &progressWatch{Key: key, Inventory: map[string]int{}, Placed: map[string]int{}, LastAt: now}
		s.state.Progress = w
		if s.state.Pending != nil && !s.state.Pending.PreparedAt.IsZero() {
			w.LastAt = s.state.Pending.PreparedAt
		}
		w.PlanRun = planRun(o)
		w.MaxStep = o.Plan.Step
		for _, item := range watchedItems(target) {
			w.Inventory[item] = o.Game.count(item)
		}
		for item, count := range o.Probe.Placed {
			w.Placed[item] = count
		}
		w.ResearchName, w.ResearchProgress = o.Probe.CurrentResearch, o.Probe.ResearchProgress
		w.Techs = len(o.Probe.Researched)
		s.state.LastProgressAt = w.LastAt
		return now.Sub(w.LastAt) >= s.stallWindow()
	}
	progress := false
	if run := planRun(o); run != w.PlanRun {
		w.PlanRun, w.MaxStep = run, o.Plan.Step
	} else if o.Plan.Step > w.MaxStep {
		w.MaxStep = o.Plan.Step
		progress = true
	}
	for _, item := range watchedItems(target) {
		if count := o.Game.count(item); count > w.Inventory[item] {
			w.Inventory[item] = count
			progress = true
		}
	}
	for item, count := range o.Probe.Placed {
		if count > w.Placed[item] {
			w.Placed[item] = count
			progress = true
		}
	}
	if len(o.Probe.Researched) > w.Techs {
		w.Techs = len(o.Probe.Researched)
		progress = true
	}
	if o.Probe.CurrentResearch != w.ResearchName {
		w.ResearchName, w.ResearchProgress = o.Probe.CurrentResearch, o.Probe.ResearchProgress
		if w.ResearchName != "" {
			progress = true
		}
	} else if o.Probe.ResearchProgress > w.ResearchProgress {
		w.ResearchProgress = o.Probe.ResearchProgress
		progress = true
	}
	if progress {
		w.LastAt = now
	}
	s.state.LastProgressAt = w.LastAt
	return now.Sub(w.LastAt) >= s.stallWindow()
}

func watchedItems(target string) []string {
	items := []string{"iron-plate", "copper-plate", "coal"}
	if target != "" {
		items = append(items, target)
	}
	return items
}

func stallDetail(window time.Duration, o observation) string {
	label := window.String()
	if window%time.Minute == 0 {
		label = fmt.Sprintf("%dm", window/time.Minute)
	}
	return fmt.Sprintf("no progress for %s at plan %s step %d/%d doing %s", label, o.Plan.Name, o.Plan.Step, o.Plan.Steps, o.Plan.Doing)
}

func (s *supervisor) recordResearch(p victoryProbe) {
	now := s.now().UTC()
	s.state.Research = researchStatus{Name: p.CurrentResearch, ProgressPct: math.Round(p.ResearchProgress*1000) / 10}
	count := len(p.Researched)
	s.state.TechsResearched = count
	samples := s.state.TechSamples
	if len(samples) == 0 || now.Sub(samples[len(samples)-1].At) >= 5*time.Minute || samples[len(samples)-1].Count != count {
		samples = append(samples, techSample{At: now, Count: count})
	}
	cutoff := now.Add(-researchWindow)
	first := 0
	for first+1 < len(samples) && samples[first+1].At.Before(cutoff) {
		first++
	}
	samples = samples[first:]
	if len(samples) > 80 {
		samples = samples[len(samples)-80:]
	}
	s.state.TechSamples = samples
	s.state.TechsPerHour = techsPerHour(samples, now)
}

func techsPerHour(samples []techSample, now time.Time) float64 {
	if len(samples) < 2 {
		return 0
	}
	start := samples[0].At
	if cutoff := now.Add(-researchWindow); start.Before(cutoff) {
		start = cutoff
	}
	duration := samples[len(samples)-1].At.Sub(start).Hours()
	if duration <= 0 {
		return 0
	}
	return math.Max(0, float64(samples[len(samples)-1].Count-samples[0].Count)/duration)
}
