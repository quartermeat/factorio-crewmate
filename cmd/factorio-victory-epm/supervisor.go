package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type decision struct {
	Intent string `json:"intent"`
	Item   string `json:"item"`
	Count  int    `json:"count"`
	Gap    string `json:"gap"`
	Reason string `json:"reason"`
}

type campaignObservation struct {
	State      string    `json:"state"`
	Milestone  string    `json:"milestone"`
	Error      string    `json:"error"`
	Completed  []string  `json:"completed"`
	GameTick   int       `json:"game_tick"`
	ObservedAt time.Time `json:"observed_at"`
}

type gameStatus struct {
	Tick int `json:"tick"`
	Body struct {
		Missing   bool             `json:"missing"`
		Inventory luaList[invItem] `json:"inventory"`
	} `json:"body"`
	Research  any `json:"research"`
	Platforms any `json:"platforms"`
}

type invItem struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (g gameStatus) count(item string) int {
	n := 0
	for _, v := range g.Body.Inventory {
		if v.Name == item {
			n += v.Count
		}
	}
	return n
}

type jobStatus struct {
	State, Kind, Item, Tech, WaitingOn string
	Count                              int
	LastResearch                       *struct {
		Tech    string `json:"tech"`
		Outcome string `json:"outcome"`
		Tick    int    `json:"tick"`
	} `json:"last_research"`
}
type planStatus struct {
	Name, State, Doing, Error string
	Step, Steps               int
	Elapsed                   int `json:"elapsed"`
}
type recipeStatus struct{ Names, Locked []string }

type observation struct {
	Campaign     campaignObservation `json:"campaign"`
	Game         gameStatus          `json:"game"`
	Job          jobStatus           `json:"job"`
	Plan         planStatus          `json:"plan"`
	Research     json.RawMessage     `json:"research"`
	Recipes      recipeStatus        `json:"recipes"`
	Probe        victoryProbe        `json:"victory_probe"`
	LastAction   string              `json:"last_action,omitempty"`
	LastOutcome  string              `json:"last_outcome,omitempty"`
	Worker       *workerRecord       `json:"worker,omitempty"`
	ReviewedGaps []string            `json:"reviewed_gaps,omitempty"`
	LocalWork    string              `json:"local_work,omitempty"`
	// BootstrapBlocked means the runner still owns the game but reported a
	// blocker; only hold and delegate are allowed.
	BootstrapBlocked bool `json:"bootstrap_blocked,omitempty"`
}

type pendingAction struct {
	Intent       string    `json:"intent"`
	Item         string    `json:"item,omitempty"`
	Target       int       `json:"target,omitempty"`
	Before       int       `json:"before,omitempty"`
	PlacedBefore int       `json:"placed_before,omitempty"`
	Tick         int       `json:"tick"`
	PreparedAt   time.Time `json:"prepared_at"`
	Accepted     bool      `json:"accepted"`
	SeenRunning  bool      `json:"seen_running"`
}

type state struct {
	Phase        string         `json:"phase"`
	Detail       string         `json:"detail"`
	ObservedAt   time.Time      `json:"observed_at"`
	GameTick     int            `json:"game_tick"`
	WorldSeed    uint32         `json:"world_seed,omitempty"`
	LastAction   string         `json:"last_action,omitempty"`
	LastOutcome  string         `json:"last_outcome,omitempty"`
	FailedAction string         `json:"failed_action,omitempty"`
	Pending      *pendingAction `json:"pending,omitempty"`
	Worker       *workerRecord  `json:"worker,omitempty"`
	ReviewedGaps []string       `json:"reviewed_gaps,omitempty"`
	GapAttempts  map[string]int `json:"gap_attempts,omitempty"`
	OwnerBlocked bool           `json:"owner_blocked,omitempty"`
	NextDecision time.Time      `json:"next_decision,omitempty"`
	Failures     int            `json:"failures,omitempty"`
	// UpkeepStreak counts line-upkeep runs since the last delivery or research
	// job; after two the reflex hand-crafts instead of servicing again.
	UpkeepStreak    int            `json:"upkeep_streak,omitempty"`
	Victory         *victoryProbe  `json:"victory,omitempty"`
	Research        researchStatus `json:"research"`
	TechsResearched int            `json:"techs_researched"`
	TechsPerHour    float64        `json:"techs_per_hour"`
	TechSamples     []techSample   `json:"tech_samples,omitempty"`
	LastProgressAt  time.Time      `json:"last_progress_at,omitempty"`
	Progress        *progressWatch `json:"progress_watch,omitempty"`
}

type workerManager interface {
	Start(context.Context, string) (*workerRecord, error)
	Refresh(context.Context, *workerRecord) (string, error)
}
type supervisor struct {
	cfg     config
	game    gameClient
	model   modelClient
	workers workerManager
	now     func() time.Time
	state   state
}

func (s *supervisor) path() string { return filepath.Join(s.cfg.State, "status.json") }
func (s *supervisor) load() error {
	raw, err := os.ReadFile(s.path())
	if os.IsNotExist(err) {
		s.state = state{Phase: "starting"}
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &s.state)
}
func (s *supervisor) save(phase, detail string) error {
	previous := s.state.Phase
	s.state.Phase, s.state.Detail, s.state.ObservedAt = phase, detail, s.now().UTC()
	if err := writeJSON(s.path(), s.state); err != nil {
		return err
	}
	logPath := filepath.Join(s.cfg.State, "events.jsonl")
	st, statErr := os.Stat(logPath)
	if phase != previous || statErr != nil || s.now().Sub(st.ModTime()) >= 5*time.Minute {
		event, _ := json.Marshal(struct {
			At     time.Time `json:"at"`
			Phase  string    `json:"phase"`
			Detail string    `json:"detail"`
			Tick   int       `json:"tick"`
		}{s.state.ObservedAt, phase, detail, s.state.GameTick})
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err = f.Write(append(event, '\n')); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
	}
	log.Printf("%s: %s", phase, detail)
	return nil
}

func (s *supervisor) readGame(ctx context.Context, camp campaignObservation) (observation, error) {
	o := observation{Campaign: camp, LastAction: s.state.LastAction, LastOutcome: s.state.LastOutcome, Worker: s.state.Worker, ReviewedGaps: s.state.ReviewedGaps, LocalWork: readBounded(localWorkPath(s.cfg), 16<<10)}
	for _, call := range []struct {
		name string
		dest any
	}{{"status", &o.Game}, {"job_status", &o.Job}, {"plan_status", &o.Plan}, {"research", &o.Research}, {"recipes", &o.Recipes}} {
		raw, err := s.game.Call(ctx, call.name, nil)
		if err != nil {
			return o, fmt.Errorf("%s: %w", call.name, err)
		}
		if err := json.Unmarshal(raw, call.dest); err != nil {
			return o, fmt.Errorf("%s JSON: %w", call.name, err)
		}
	}
	p, err := s.game.Probe(ctx)
	if err != nil {
		return o, err
	}
	o.Probe = p
	if o.Game.Tick == 0 || o.Probe.Tick == 0 || o.Game.Tick != o.Probe.Tick && o.Probe.Tick < o.Game.Tick {
		return o, fmt.Errorf("inconsistent game ticks")
	}
	return o, nil
}

func (s *supervisor) step(ctx context.Context) error {
	var camp campaignObservation
	raw, err := os.ReadFile(filepath.Join(s.cfg.Campaign, "data/campaign-status.json"))
	if err != nil {
		return s.unavailable(fmt.Sprintf("campaign status: %v", err))
	}
	if err := json.Unmarshal(raw, &camp); err != nil {
		return s.unavailable(fmt.Sprintf("campaign status JSON: %v", err))
	}
	if camp.State != "bootstrap-complete" {
		if camp.State == "blocked" {
			return s.bootstrapBlocked(ctx, camp)
		}
		return s.save("waiting-runner", fmt.Sprintf("%s: %s at tick %d", camp.State, camp.Milestone, camp.GameTick))
	}
	o, err := s.readGame(ctx, camp)
	if err != nil {
		return s.unavailable(err.Error())
	}
	if s.state.WorldSeed != 0 && o.Probe.Seed != s.state.WorldSeed {
		return s.save("blocked-lineage", "world seed changed; refusing to treat a new world as campaign progress")
	}
	if s.state.GameTick != 0 && o.Game.Tick < s.state.GameTick {
		return s.save("blocked-lineage", "game tick moved backward; inspect campaign save lineage")
	}
	if o.Probe.Speed != 0 && o.Probe.Speed != 1 {
		return s.save("blocked-fair-play", "game speed differs from one")
	}
	s.state.WorldSeed = o.Probe.Seed
	s.state.GameTick = o.Game.Tick
	s.recordResearch(o.Probe)
	if s.state.OwnerBlocked {
		approved, err := os.ReadFile(filepath.Join(s.cfg.State, "resume-owner"))
		if err == nil && strings.TrimSpace(string(approved)) == "resume" {
			s.state.OwnerBlocked = false
			os.Remove(filepath.Join(s.cfg.State, "resume-owner"))
			return s.save("owner-acknowledged", "host returned control to supervisor")
		}
		return s.save("blocked-owner", "human or another controller has priority; awaiting explicit resume")
	}
	if !o.Probe.SpaceAge {
		return s.save("blocked-target", "live game does not have Space Age enabled")
	}
	if o.Probe.Finished || o.Probe.Continuing {
		atEdge := false
		for _, p := range o.Probe.Platforms {
			if strings.Contains(strings.ToLower(p.Location), "solar-system-edge") {
				atEdge = true
			}
		}
		if atEdge {
			s.state.Victory = &o.Probe
			return s.save("victory", "engine finished and platform observed at solar-system-edge")
		}
		return s.save("blocked-evidence", "engine finished but no platform at solar-system-edge in probe")
	}
	if s.state.Victory != nil {
		s.state.Victory = nil
	}
	if done, err := s.handleWorker(ctx); done {
		return err
	}
	// The host EPM may run a long directive itself (named one per line in
	// host-plans). Observe it; never latch it as a foreign owner.
	if o.Plan.State == "running" && slices.Contains(strings.Fields(readBounded(filepath.Join(s.cfg.State, "host-plans"), 4096)), o.Plan.Name) && s.state.Pending == nil {
		if s.watchProgress("host:"+planRun(o), o, "") {
			detail := stallDetail(s.stallWindow(), o)
			log.Printf("HOST PLAN STALLED: %s", detail)
			return s.save("host-plan-stalled", detail)
		}
		return s.save("host-plan-running", fmt.Sprintf("host directive %s at step %d/%d doing %s; carrying iron-plate %d copper-plate %d coal %d", o.Plan.Name, o.Plan.Step, o.Plan.Steps, o.Plan.Doing, o.Game.count("iron-plate"), o.Game.count("copper-plate"), o.Game.count("coal")))
	}
	if s.state.Pending != nil {
		return s.checkPending(ctx, o)
	}
	s.state.Progress = nil
	if o.Job.State != "idle" || o.Plan.State == "running" {
		s.state.OwnerBlocked = true
		return s.save("blocked-owner", fmt.Sprintf("foreign job %s %s; plan %s %s", o.Job.State, o.Job.Item, o.Plan.Name, o.Plan.State))
	}
	// Scripted reflex first: research must never stall for want of a model.
	if d, ok := scienceReflex(o); ok {
		if d.Intent == "hold" {
			return s.expandOrHold(ctx, o, d.Reason)
		}
		if d.Intent == "upkeep" && s.state.UpkeepStreak >= 2 && d.Item != "" &&
			!slices.Contains(o.Recipes.Locked, d.Item) && slices.Contains(o.Recipes.Names, d.Item) {
			d = decision{Intent: "build", Item: d.Item, Count: 10, Reason: "reflex: line upkeep did not restore " + d.Item + "; hand crafting"}
		}
		if d.Intent == "upkeep" && s.now().Before(s.state.NextDecision) {
			return s.save("cooldown", "waiting for line output after upkeep")
		}
		return s.execute(ctx, o, d)
	}
	if s.now().Before(s.state.NextDecision) {
		return s.save("cooldown", "waiting before next Claude decision")
	}
	d, err := s.model.Decide(ctx, o)
	if err != nil {
		s.state.Failures++
		s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
		return s.save("provider-retry", err.Error())
	}
	if err := validateDecision(d, o); err != nil {
		s.state.Failures++
		s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
		return s.save("invalid-decision", err.Error())
	}
	s.state.Failures = 0
	s.state.NextDecision = s.now().Add(2 * time.Minute)
	switch d.Intent {
	case "hold":
		if scienceLineProducing(o) {
			return s.expandOrHold(ctx, o, d.Reason)
		}
		return s.save("holding", d.Reason)
	case "delegate":
		if s.state.GapAttempts[d.Gap] >= 5 {
			return s.save("blocked-gap", "five supervised workers used for this gap; host review required")
		}
		return s.delegate(ctx, d)
	case "build", "research":
		return s.execute(ctx, o, d)
	}
	return fmt.Errorf("unreachable intent")
}

// handleWorker supervises an outstanding worker. It reports done=true when
// this cycle is fully handled. A failed worker is recorded and cleared, with
// backoff, so the next decision can choose again instead of latching.
func (s *supervisor) handleWorker(ctx context.Context) (bool, error) {
	w := s.state.Worker
	if w == nil {
		return false, nil
	}
	if w.Verified {
		approved, err := os.ReadFile(filepath.Join(s.cfg.State, "approved-worker-id"))
		if err == nil && strings.TrimSpace(string(approved)) == w.ID {
			s.state.ReviewedGaps = append(s.state.ReviewedGaps, w.Gap)
			s.state.Worker = nil
			s.state.NextDecision = s.now().Add(10 * time.Minute)
			os.Remove(filepath.Join(s.cfg.State, "approved-worker-id"))
			return true, s.save("integration-acknowledged", "host approved worker integration; resuming campaign decisions")
		}
	}
	phase, err := s.workers.Refresh(ctx, w)
	if err != nil {
		return true, s.unavailable("worker check: " + err.Error())
	}
	if phase == "blocked-worker" {
		s.state.LastOutcome = fmt.Sprintf("worker %s for gap %s failed: %s", w.ID, w.Gap, w.Detail)
		s.state.Worker = nil
		s.state.Failures++
		s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
		return true, s.save("worker-failed", s.state.LastOutcome)
	}
	return true, s.save(phase, fmt.Sprintf("gap %s: %s", w.Gap, w.Detail))
}

func (s *supervisor) delegate(ctx context.Context, d decision) error {
	// The host EPM lists gaps it is already working on, one per line, so the
	// standing EPM never starts a duplicate worker for them.
	if host := readBounded(filepath.Join(s.cfg.State, "host-gaps"), 4096); slices.Contains(strings.Fields(host), d.Gap) {
		return s.save("holding", "host EPM already owns gap "+d.Gap+"; "+d.Reason)
	}
	if s.state.GapAttempts[d.Gap] >= 5 {
		return s.save("blocked-gap", "five supervised workers used for gap "+d.Gap+"; host review required")
	}
	if s.state.GapAttempts == nil {
		s.state.GapAttempts = map[string]int{}
	}
	s.state.GapAttempts[d.Gap]++
	s.state.LastAction = "delegate:" + d.Gap
	w, err := s.workers.Start(ctx, d.Gap)
	if err != nil {
		s.state.LastOutcome = fmt.Sprintf("worker start for gap %s failed: %v", d.Gap, err)
		s.state.Failures++
		s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
		return s.save("worker-failed", s.state.LastOutcome)
	}
	s.state.Worker = w
	return s.save("worker-running", d.Reason)
}

// bootstrapBlocked lets Claude diagnose a runner blocker and delegate a fix
// while the runner keeps ownership of the game: no game-changing calls.
func (s *supervisor) bootstrapBlocked(ctx context.Context, camp campaignObservation) error {
	if done, err := s.handleWorker(ctx); done {
		return err
	}
	if s.now().Before(s.state.NextDecision) {
		return s.save("blocked-runner", camp.Error)
	}
	o, err := s.readGame(ctx, camp)
	if err != nil {
		return s.save("blocked-runner", camp.Error+"; game read failed: "+err.Error())
	}
	s.recordResearch(o.Probe)
	o.BootstrapBlocked = true
	d, err := s.model.Decide(ctx, o)
	if err == nil {
		err = validateDecision(d, o)
	}
	if err != nil {
		s.state.Failures++
		s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
		return s.save("blocked-runner", camp.Error+"; diagnosis failed: "+err.Error())
	}
	s.state.Failures = 0
	s.state.NextDecision = s.now().Add(2 * time.Minute)
	if d.Intent == "delegate" {
		return s.delegate(ctx, d)
	}
	return s.save("blocked-runner", camp.Error+"; EPM: "+d.Reason)
}

func readBounded(path string, limit int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, limit)
	n, _ := io.ReadFull(f, b)
	return string(b[:n])
}

// execute sends one validated build or research order through Crew's job API,
// recording it as pending before the call so a lost reply is never resent.
func (s *supervisor) execute(ctx context.Context, o observation, d decision) error {
	fingerprint := fmt.Sprintf("%s:%s:%d", d.Intent, d.Item, d.Count)
	if s.state.FailedAction == fingerprint {
		return s.save("blocked-repeat", "prior attempt failed or is uncertain; choose a prerequisite or implementation gap")
	}
	if d.Intent == "build" && s.state.LastAction == fingerprint && strings.HasPrefix(s.state.LastOutcome, "Crew build directive finished") && !strings.HasSuffix(d.Item, "-science-pack") {
		return s.save("blocked-repeat", "the same placement was just completed; choose a new quantity or prerequisite")
	}
	p := &pendingAction{Intent: d.Intent, Item: d.Item, Target: d.Count, Before: o.Game.count(d.Item), PlacedBefore: o.Probe.Placed[d.Item], Tick: o.Game.Tick, PreparedAt: s.now().UTC()}
	if d.Intent == "expand" {
		p.PlacedBefore = o.Probe.Placed["lab"]
		p.Target = p.PlacedBefore + 1
	}
	s.state.Pending = p
	s.state.Progress = nil
	s.state.LastAction = fingerprint
	s.watchProgress(actionWatchKey(fingerprint, p), o, p.Item)
	if err := s.save("action-prepared", d.Reason); err != nil {
		return err
	}
	name := "job_build"
	var arg any = map[string]any{"item": d.Item, "count": d.Count}
	if d.Intent == "research" {
		name = "job_research"
		arg = nil
	} else if d.Intent == "upkeep" {
		name = "request"
		arg = map[string]any{"directive": "line-upkeep", "player": "victory-epm"}
	} else if d.Intent == "deliver" {
		name = "request"
		arg = map[string]any{"directive": "deliver", "player": "victory-epm",
			"parameters": map[string]any{"item": d.Item, "into": "lab", "count": d.Count, "reach": 512}}
	} else if d.Intent == "expand" {
		name = "request"
		arg = map[string]any{"directive": "lab-expand", "player": "victory-epm"}
	}
	if _, err := s.game.Call(ctx, name, arg); err != nil {
		if notDelivered(err) {
			s.state.Pending = nil
			s.state.LastAction = ""
			s.state.Failures++
			s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
			return s.save("action-not-sent", fmt.Sprintf("%s not delivered (server unreachable); will decide again: %v", name, err))
		}
		return s.save("action-uncertain", fmt.Sprintf("%s call failed; inspect live state before any retry: %v", name, err))
	}
	p.Accepted = true
	return s.save("action-accepted", d.Reason)
}

const maxLabRow = 12

func scienceLineProducing(o observation) bool {
	if o.Probe.CurrentResearch == "" {
		return false
	}
	for _, pack := range o.Probe.CurrentIngredients {
		for _, assembler := range o.Probe.Assemblers {
			if assembler.Recipe == pack && assembler.Status == "working" {
				return true
			}
		}
	}
	return false
}

func (s *supervisor) expandOrHold(ctx context.Context, o observation, reason string) error {
	count := o.Probe.Placed["lab"]
	if count < 2 || count >= maxLabRow {
		return s.save("line-working", fmt.Sprintf("%s; %d labs placed (limit %d)", reason, count, maxLabRow))
	}
	d := decision{Intent: "expand", Count: count, Reason: fmt.Sprintf("research running; extend fed lab row from %d labs", count)}
	fingerprint := fmt.Sprintf("%s:%s:%d", d.Intent, d.Item, d.Count)
	if s.state.FailedAction == fingerprint {
		return s.save("line-working", fmt.Sprintf("lab expansion failed at %d labs; %s", count, s.state.LastOutcome))
	}
	return s.execute(ctx, o, d)
}

// pairedPacks counts a pack only in labs that also hold every other pack the
// current research needs: red packs in a red-only lab never get consumed while
// green sits in another lab (live: automation-2 stuck at 55%, v0.28.0).
// Without per-lab data it falls back to the lab total.
func pairedPacks(p victoryProbe, pack string) int {
	if len(p.LabInventories) == 0 {
		return p.LabPacks[pack]
	}
	total := 0
	for _, lab := range p.LabInventories {
		complete := true
		for _, other := range p.CurrentIngredients {
			if other == pack {
				continue
			}
			if n, _ := lab[other].(float64); n <= 0 {
				complete = false
				break
			}
		}
		if complete {
			n, _ := lab[pack].(float64)
			total += int(n)
		}
	}
	return total
}

// scienceReflex lets a built line feed research before ordering hand crafting.
func scienceReflex(o observation) (decision, bool) {
	if o.Probe.CurrentResearch == "" || o.Probe.Labs["missing_science_packs"] == 0 {
		return decision{}, false
	}
	// Most-missing pack first: with red in every lab and green in none, every
	// red count pairs to zero, but green is what the labs are waiting on.
	packs := slices.Clone([]string(o.Probe.CurrentIngredients))
	slices.SortStableFunc(packs, func(a, b string) int { return o.Probe.LabPacks[a] - o.Probe.LabPacks[b] })
	for _, pack := range packs {
		// Labs already holding this pack are waiting on another one; servicing
		// or crafting more of it is wasted work (live: 60 red held, green missing).
		if pairedPacks(o.Probe, pack) >= 10 {
			continue
		}
		have := o.Game.count(pack)
		present, working, output := false, false, false
		for _, assembler := range o.Probe.Assemblers {
			if assembler.Recipe != pack {
				continue
			}
			present = true
			working = working || assembler.Status == "working"
			output = output || assembler.Output > 0
		}
		if present && have > 0 {
			return decision{Intent: "deliver", Item: pack, Count: min(have, 50),
				Reason: "reflex: carry line-made " + pack + " to labs"}, true
		}
		if have >= 5 {
			continue
		}
		if output {
			return decision{Intent: "upkeep", Item: pack, Reason: "reflex: collect " + pack + " from the line"}, true
		}
		if working {
			return decision{Intent: "hold", Reason: "reflex: " + pack + " line is producing for the labs"}, true
		}
		if present {
			return decision{Intent: "upkeep", Item: pack, Reason: "reflex: service " + pack + " line before hand crafting"}, true
		}
		if slices.Contains(o.Recipes.Locked, pack) || !slices.Contains(o.Recipes.Names, pack) {
			continue
		}
		return decision{Intent: "build", Item: pack, Count: 10, Reason: "reflex: labs need " + pack + " for " + o.Probe.CurrentResearch}, true
	}
	return decision{Intent: "research", Reason: "reflex: carry science packs to labs for " + o.Probe.CurrentResearch}, true
}

func (s *supervisor) unavailable(detail string) error {
	return s.save("unavailable", detail)
}

func (s *supervisor) checkPending(ctx context.Context, o observation) error {
	p := s.state.Pending
	// An order prepared but never accepted, where the game shows no job and no
	// plan running two minutes later, never ran (e.g. the server was restarting).
	if !p.Accepted && o.Job.State == "idle" && o.Plan.State != "running" && s.now().Sub(p.PreparedAt) > 2*time.Minute {
		s.state.Pending = nil
		s.state.LastAction = ""
		return s.save("action-not-sent", "previous order never reached the game; will decide again")
	}
	if o.Job.State == "running" {
		if p.Intent == "build" && (o.Job.Kind != "build" || o.Job.Item != p.Item || o.Job.Count != p.Target) {
			s.state.OwnerBlocked = true
			return s.save("blocked-owner", "another job replaced the supervisor's order")
		}
		if p.Intent == "research" && o.Job.Kind != "research" {
			s.state.OwnerBlocked = true
			return s.save("blocked-owner", "another job replaced the supervisor's research order")
		}
	}
	planOwned := o.Plan.State == "running" && ((p.Intent == "upkeep" && o.Plan.Name == "line-upkeep") ||
		(p.Intent == "deliver" && o.Plan.Name == "deliver") ||
		(p.Intent == "expand" && o.Plan.Name == "lab-expand") ||
		((p.Intent == "build" || p.Intent == "research") && (p.SeenRunning || (p.Accepted && o.Plan.Elapsed > 0 && o.Game.Tick-o.Plan.Elapsed >= p.Tick))))
	if o.Job.State == "running" || planOwned {
		key := actionWatchKey(s.state.LastAction, p)
		if s.watchProgress(key, o, p.Item) {
			detail := stallDetail(s.stallWindow(), o)
			if _, err := s.game.Call(ctx, "job_stop", nil); err != nil {
				detail += "; job_stop failed: " + err.Error()
			}
			s.state.FailedAction = s.state.LastAction
			s.state.LastOutcome = detail
			s.state.Pending = nil
			s.state.Progress = nil
			s.state.Failures++
			s.state.NextDecision = s.now().Add(backoff(s.state.Failures))
			return s.save("blocked-action", detail)
		}
	}
	if o.Job.State == "running" {
		p.SeenRunning = true
		return s.save("observing-action", fmt.Sprintf("%s at tick %d; plan %s %s %d/%d", s.state.LastAction, o.Game.Tick, o.Plan.Name, o.Plan.State, o.Plan.Step, o.Plan.Steps))
	}
	if o.Plan.State == "running" {
		if (p.Intent == "upkeep" && o.Plan.Name == "line-upkeep") ||
			(p.Intent == "deliver" && o.Plan.Name == "deliver") ||
			(p.Intent == "expand" && o.Plan.Name == "lab-expand") {
			p.SeenRunning = true
		}
		return s.save("observing-action", fmt.Sprintf("plan %s step %d/%d doing %s at tick %d", o.Plan.Name, o.Plan.Step, o.Plan.Steps, o.Plan.Doing, o.Game.Tick))
	}
	startedAfter := o.Plan.Elapsed > 0 && o.Game.Tick-o.Plan.Elapsed >= p.Tick
	if p.Intent == "expand" && p.Accepted && (p.SeenRunning || startedAfter) && o.Plan.Name == "lab-expand" && o.Plan.State == "done" {
		if o.Probe.Placed["lab"] <= p.PlacedBefore {
			s.state.FailedAction = s.state.LastAction
			s.state.LastOutcome = "lab-expand finished without placing a lab"
			s.state.Pending = nil
			return s.save("blocked-action", s.state.LastOutcome)
		}
		s.state.LastOutcome = fmt.Sprintf("lab row grew from %d to %d at tick %d", p.PlacedBefore, o.Probe.Placed["lab"], o.Game.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		s.state.NextDecision = s.now().Add(2 * time.Minute)
		return s.save("action-complete", s.state.LastOutcome)
	}
	if p.Intent == "upkeep" && p.Accepted && (p.SeenRunning || startedAfter) && o.Plan.Name == "line-upkeep" && o.Plan.State == "done" {
		s.state.UpkeepStreak++
		s.state.LastOutcome = fmt.Sprintf("line upkeep completed at tick %d", o.Game.Tick)
		s.state.Pending = nil
		s.state.FailedAction = ""
		s.state.NextDecision = s.now().Add(2 * time.Minute)
		return s.save("action-complete", s.state.LastOutcome)
	}
	if p.Intent == "deliver" && p.Accepted && (p.SeenRunning || startedAfter) && o.Plan.Name == "deliver" && o.Plan.State == "done" {
		s.state.UpkeepStreak = 0
		s.state.LastOutcome = fmt.Sprintf("delivered line-made %s at tick %d", p.Item, o.Game.Tick)
		s.state.Pending = nil
		s.state.FailedAction = ""
		return s.save("action-complete", s.state.LastOutcome)
	}
	if p.Intent == "build" && p.Accepted && o.Probe.Placed[p.Item] > p.PlacedBefore {
		s.state.LastOutcome = fmt.Sprintf("%s placed: %d -> %d at tick %d", p.Item, p.PlacedBefore, o.Probe.Placed[p.Item], o.Game.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		return s.save("action-complete", s.state.LastOutcome)
	}
	if p.Intent == "build" && o.Game.count(p.Item) >= p.Target {
		s.state.LastOutcome = fmt.Sprintf("%s reached %d at tick %d", p.Item, o.Game.count(p.Item), o.Game.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		return s.save("action-complete", s.state.LastOutcome)
	}
	// A short job can start and finish between two observations; a build plan
	// that began after the order was prepared is this order's plan.
	if p.Intent == "build" && p.Accepted && (p.SeenRunning || startedAfter) && o.Plan.State == "done" && o.Plan.Name == "build" {
		s.state.UpkeepStreak = 0
		s.state.LastOutcome = fmt.Sprintf("Crew build directive finished for %s at tick %d; placement count needs game-side audit", p.Item, o.Game.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		return s.save("action-complete", s.state.LastOutcome)
	}
	// A delivery can finish between observations; the job reports its last
	// research outcome with a tick.
	if p.Intent == "research" && p.Accepted && o.Job.LastResearch != nil && o.Job.LastResearch.Tick >= p.Tick {
		s.state.UpkeepStreak = 0
		s.state.LastOutcome = fmt.Sprintf("research job for %s ended %s at tick %d", o.Job.LastResearch.Tech, o.Job.LastResearch.Outcome, o.Job.LastResearch.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		return s.save("action-complete", s.state.LastOutcome)
	}
	if p.Intent == "research" && p.Accepted && p.SeenRunning {
		s.state.LastOutcome = fmt.Sprintf("research feeding job ended at tick %d; technology still needs evidence", o.Game.Tick)
		s.state.FailedAction = ""
		s.state.Pending = nil
		return s.save("action-complete", s.state.LastOutcome)
	}
	if o.Plan.State == "failed" || o.Plan.State == "blocked" {
		s.state.FailedAction = s.state.LastAction
		s.state.LastOutcome = fmt.Sprintf("plan %s: %s", o.Plan.State, o.Plan.Error)
		s.state.Pending = nil
		return s.save("blocked-action", s.state.LastOutcome)
	}
	// Accepted but never seen running, with Crew idle and no plan for three
	// minutes: the job never ran (e.g. a server restart dropped it). Clear it
	// so the campaign can decide again; this is not a failed target.
	if p.Accepted && !p.SeenRunning && o.Job.State == "idle" && o.Plan.State != "running" && s.now().Sub(p.PreparedAt) > 3*time.Minute {
		s.state.LastOutcome = "accepted order never ran; cleared after 3 idle minutes"
		s.state.Pending = nil
		s.state.LastAction = ""
		return s.save("action-not-run", s.state.LastOutcome)
	}
	last := p.PreparedAt
	if s.state.Progress != nil && s.state.Progress.LastAt.After(last) {
		last = s.state.Progress.LastAt
	}
	if s.now().Sub(last) > s.stallWindow() {
		s.state.FailedAction = s.state.LastAction
		s.state.LastOutcome = "prepared action has no verified completion; exact outcome unresolved"
		s.state.Pending = nil
		return s.save("blocked-action", s.state.LastOutcome)
	}
	return s.save("action-uncertain", "action outcome unresolved; refusing duplicate order")
}

// notDelivered reports errors where the request provably never reached the
// game: the TCP connection to RCON was refused, or the password file was
// unreadable before any connection was made.
func notDelivered(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "connection refused") || strings.Contains(msg, "read campaign RCON password")
}

// backoff grows with consecutive failures but never past 10 minutes: an
// hour-long wait while labs sit empty is worse than a few wasted calls.
func backoff(n int) time.Duration {
	if n > 3 {
		n = 3
	}
	d := time.Duration(1<<n) * time.Minute
	if d > 10*time.Minute {
		d = 10 * time.Minute
	}
	return d
}

func validateDecision(d decision, o observation) error {
	if len(d.Reason) == 0 || len(d.Reason) > 300 {
		return fmt.Errorf("decision needs a concise reason")
	}
	if o.BootstrapBlocked && d.Intent != "hold" && d.Intent != "delegate" {
		return fmt.Errorf("runner owns the game during bootstrap; only hold or delegate allowed")
	}
	switch d.Intent {
	case "hold":
		if d.Item != "" || d.Gap != "" || d.Count != 0 {
			return fmt.Errorf("hold has unexpected fields")
		}
	case "build":
		if d.Gap != "" || d.Count < 1 || d.Count > 100 || !slices.Contains(o.Recipes.Names, d.Item) || slices.Contains(o.Recipes.Locked, d.Item) {
			return fmt.Errorf("build item is not an unlocked recipe with count 1..100")
		}
	case "research":
		if d.Item != "" || d.Gap != "" || d.Count != 0 {
			return fmt.Errorf("research has unexpected fields")
		}
		if o.Probe.Queue == 0 && o.Probe.CurrentResearch == "" {
			return fmt.Errorf("no existing research queue observed")
		}
	case "delegate":
		if _, ok := gaps[d.Gap]; d.Item != "" || d.Count != 0 || !ok {
			return fmt.Errorf("unknown delegate gap")
		}
		if o.BootstrapBlocked && slices.Contains(o.ReviewedGaps, d.Gap) {
			return fmt.Errorf("gap %s already integrated; awaiting live deploy and runner resume", d.Gap)
		}
	default:
		return fmt.Errorf("unknown intent %q", d.Intent)
	}
	return nil
}
