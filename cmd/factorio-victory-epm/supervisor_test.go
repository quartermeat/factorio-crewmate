package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeGame struct {
	job        string
	plan       string
	planName   string
	itemCount  int
	calls      []string
	failAction bool
	probe      victoryProbe
}

func (f *fakeGame) Call(_ context.Context, name string, _ any) (json.RawMessage, error) {
	f.calls = append(f.calls, name)
	if name == "job_build" {
		if f.failAction {
			return nil, errors.New("reply lost")
		}
		f.job = "running"
		return json.RawMessage(`{}`), nil
	}
	switch name {
	case "status":
		return json.RawMessage(`{"tick":100,"body":{"inventory":[{"name":"lab","count":` + itoa(f.itemCount) + `}]}}`), nil
	case "job_status":
		if f.job == "running" {
			return json.RawMessage(`{"state":"running","kind":"build","item":"lab","count":1}`), nil
		}
		return json.RawMessage(`{"state":"idle"}`), nil
	case "plan_status":
		return json.RawMessage(`{"state":"` + f.plan + `","name":"` + f.planName + `"}`), nil
	case "research":
		return json.RawMessage(`{"researching":false}`), nil
	case "recipes":
		return json.RawMessage(`{"names":["lab"],"locked":[]}`), nil
	}
	return json.RawMessage(`{}`), nil
}
func (f *fakeGame) Probe(context.Context) (victoryProbe, error) {
	p := f.probe
	p.Tick = 101
	p.SpaceAge = true
	return p, nil
}
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	return "1"
}

type fakeModel struct {
	decision decision
	err      error
	calls    int
}

func (f *fakeModel) Decide(context.Context, observation) (decision, error) {
	f.calls++
	return f.decision, f.err
}

type fakeWorkers struct {
	calls   int
	refresh string
}

func (f *fakeWorkers) Start(context.Context, string) (*workerRecord, error) {
	f.calls++
	return &workerRecord{ID: "job-1", Gap: "power"}, nil
}
func (f *fakeWorkers) Refresh(_ context.Context, w *workerRecord) (string, error) {
	if f.refresh != "" {
		w.Detail = "worker ended failed"
		return f.refresh, nil
	}
	return "worker-running", nil
}

func testSupervisor(t *testing.T, campState string) (*supervisor, *fakeGame, *fakeModel) {
	t.Helper()
	root := t.TempDir()
	camp := filepath.Join(root, "campaign")
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(filepath.Join(camp, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(camp, "data/campaign-status.json"), []byte(`{"state":"`+campState+`","game_tick":99}`), 0600); err != nil {
		t.Fatal(err)
	}
	g := &fakeGame{plan: "idle"}
	m := &fakeModel{decision: decision{Intent: "build", Item: "lab", Count: 1, Reason: "first lab"}}
	s := &supervisor{cfg: config{Campaign: camp, State: stateDir}, game: g, model: m, workers: &fakeWorkers{}, now: func() time.Time { return time.Unix(10000, 0) }}
	s.state = state{Phase: "starting"}
	return s, g, m
}

func TestWaitsForRunnerRelease(t *testing.T) {
	s, g, m := testSupervisor(t, "running")
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(g.calls) != 0 || m.calls != 0 || s.state.Phase != "waiting-runner" {
		t.Fatalf("acted before release: %+v %v", s.state, g.calls)
	}
}

func TestActionExecutesOnceAndCompletesOnInventory(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "action-accepted" || s.state.Pending == nil || m.calls != 1 {
		t.Fatalf("did not start: %+v", s.state)
	}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "observing-action" {
		t.Fatalf("did not observe: %+v", s.state)
	}
	g.job = "idle"
	g.itemCount = 1
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "action-complete" || s.state.Pending != nil {
		t.Fatalf("did not verify: %+v", s.state)
	}
	starts := 0
	for _, v := range g.calls {
		if v == "job_build" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("%d action calls", starts)
	}
}

func TestUncertainReplySurvivesRestartWithoutResend(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	g.failAction = true
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "action-uncertain" {
		t.Fatal(s.state.Phase)
	}
	other := *s
	other.state = state{}
	if err := other.load(); err != nil {
		t.Fatal(err)
	}
	if err := other.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	starts := 0
	for _, v := range g.calls {
		if v == "job_build" {
			starts++
		}
	}
	if starts != 1 || other.state.Pending == nil {
		t.Fatalf("resent uncertain action: %d %+v", starts, other.state)
	}
}

func TestProviderFailureRetriesWithoutAction(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	m.err = errors.New("provider down")
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "provider-retry" || s.state.NextDecision.IsZero() {
		t.Fatal(s.state)
	}
	for _, v := range g.calls {
		if v == "job_build" || v == "job_research" {
			t.Fatal("action sent")
		}
	}
}

func TestRejectsUnknownAndLockedActions(t *testing.T) {
	o := observation{Recipes: recipeStatus{Names: []string{"lab"}, Locked: []string{"lab"}}}
	if validateDecision(decision{Intent: "build", Item: "lab", Count: 1, Reason: "test"}, o) == nil {
		t.Fatal("locked recipe allowed")
	}
	if validateDecision(decision{Intent: "exec", Reason: "test"}, o) == nil {
		t.Fatal("exec allowed")
	}
	if decodeDecision([]byte(`{"intent":"hold","reason":"wait"} extra`), &decision{}) == nil {
		t.Fatal("trailing model text allowed")
	}
}

func TestFakeClaudeDecisionHasNoRCONSecret(t *testing.T) {
	root := t.TempDir()
	program := filepath.Join(root, "fake-claude")
	script := "#!/bin/sh\ntest -z \"${CREWMATE_RCON_PASSWORD:-}\" || exit 42\ncat >/dev/null\nprintf '%s\\n' '{\"intent\":\"hold\",\"reason\":\"wait for power\"}'\n"
	if err := os.WriteFile(program, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREWMATE_RCON_PASSWORD", "test-secret")
	c := &claudeClient{binary: program, scratch: root}
	d, err := c.Decide(context.Background(), observation{})
	if err != nil || d.Intent != "hold" {
		t.Fatalf("fake Claude: %+v %v", d, err)
	}
}

func TestDelegatesOneWorkerAndWaits(t *testing.T) {
	s, _, m := testSupervisor(t, "bootstrap-complete")
	m.decision = decision{Intent: "delegate", Gap: "power", Reason: "power gap"}
	w := s.workers.(*fakeWorkers)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker == nil || w.calls != 1 {
		t.Fatalf("no worker: %+v", s.state)
	}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.calls != 1 || m.calls != 1 {
		t.Fatalf("duplicate worker: %d %d", w.calls, m.calls)
	}
}

func TestFakeClaudeFailureThenActionRetry(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	program := filepath.Join(s.cfg.State, "fake-claude")
	marker := filepath.Join(s.cfg.State, "called")
	script := "#!/bin/sh\ncat >/dev/null\nif [ ! -f '" + marker + "' ]; then touch '" + marker + "'; exit 1; fi\nprintf '%s\\n' '{\"intent\":\"build\",\"item\":\"lab\",\"count\":1,\"reason\":\"first lab\"}'\n"
	if err := os.WriteFile(program, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s.model = &claudeClient{binary: program, scratch: s.cfg.State}
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "provider-retry" || s.state.Pending != nil {
		t.Fatalf("provider failure: %+v", s.state)
	}
	clock = clock.Add(3 * time.Minute)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "action-accepted" || s.state.Pending == nil {
		t.Fatalf("retry action: %+v", s.state)
	}
	starts := 0
	for _, v := range g.calls {
		if v == "job_build" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("action calls: %d", starts)
	}
}

func TestFailedPlanDelegatesWithoutRepeatingOrder(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.job = "idle"
	g.plan = "failed"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.FailedAction != "build:lab:1" || s.state.Pending != nil {
		t.Fatalf("failed action not recorded: %+v", s.state)
	}
	m.decision = decision{Intent: "delegate", Gap: "power", Reason: "lab prerequisite"}
	clock = clock.Add(3 * time.Minute)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker == nil {
		t.Fatalf("did not delegate: %+v", s.state)
	}
	starts := 0
	for _, v := range g.calls {
		if v == "job_build" {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("repeated failed order %d times", starts)
	}
}

func TestPlacedBuildCompletesWithoutPocketInventory(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.job = "idle"
	g.plan = "done"
	g.planName = "build"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "action-complete" || s.state.Pending != nil {
		t.Fatalf("placed build not recognized: %+v", s.state)
	}
}

func TestProbeAcceptsEmptyLuaTables(t *testing.T) {
	var p victoryProbe
	raw := `{"tick":5,"seed":1,"speed":1,"finished":false,"continuing":false,"platforms":{},"researched":{},"assemblers":{},"space_age":true}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Platforms) != 0 || len(p.Researched) != 0 || len(p.Assemblers) != 0 {
		t.Fatalf("expected empty lists: %+v", p)
	}
	var g gameStatus
	if err := json.Unmarshal([]byte(`{"tick":5,"body":{"inventory":{}}}`), &g); err != nil {
		t.Fatal(err)
	}
	raw = `{"platforms":[{"name":"a","location":"solar-system-edge"}],"researched":["automation"]}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil || len(p.Platforms) != 1 || p.Researched[0] != "automation" {
		t.Fatalf("array decode: %v %+v", err, p)
	}
}

func TestParseStartedID(t *testing.T) {
	id, err := parseStartedID([]byte("20261201T030001-119064\n"))
	if err != nil || id != "20261201T030001-119064" {
		t.Fatalf("%q %v", id, err)
	}
	if _, err := parseStartedID([]byte(`{"id":"x"}`)); err == nil {
		t.Fatal("accepted non-id output")
	}
}

func TestContinuedVictoryCounts(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	g.probe = victoryProbe{Continuing: true, Platforms: luaList[platform]{{Name: "p", Location: "solar-system-edge"}}}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "victory" {
		t.Fatalf("phase %s", s.state.Phase)
	}
}

func TestFailedWorkerClearsWithBackoff(t *testing.T) {
	s, _, m := testSupervisor(t, "bootstrap-complete")
	m.decision = decision{Intent: "delegate", Gap: "power", Reason: "power gap"}
	w := s.workers.(*fakeWorkers)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.refresh = "blocked-worker"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker != nil || s.state.Phase != "worker-failed" || !s.state.NextDecision.After(s.now()) {
		t.Fatalf("worker latched: %+v", s.state)
	}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "cooldown" || m.calls != 1 {
		t.Fatalf("no backoff: %+v calls=%d", s.state, m.calls)
	}
}

func TestBootstrapBlockedDelegatesWithoutGameAction(t *testing.T) {
	s, g, m := testSupervisor(t, "blocked")
	m.decision = decision{Intent: "delegate", Gap: "navigation", Reason: "body frozen"}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker == nil || s.state.Worker.Gap != "power" && s.workers.(*fakeWorkers).calls != 1 {
		t.Fatalf("no delegation: %+v", s.state)
	}
	for _, c := range g.calls {
		if c == "job_build" || c == "job_research" {
			t.Fatalf("game action during bootstrap: %v", g.calls)
		}
	}
}

func TestBootstrapBlockedRejectsBuild(t *testing.T) {
	s, g, m := testSupervisor(t, "blocked")
	m.decision = decision{Intent: "build", Item: "lab", Count: 1, Reason: "lab"}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Phase != "blocked-runner" || s.state.Pending != nil {
		t.Fatalf("build accepted: %+v", s.state)
	}
	for _, c := range g.calls {
		if c == "job_build" {
			t.Fatal("job_build sent during bootstrap")
		}
	}
}

func TestBootstrapBlockedHoldsIntegratedGap(t *testing.T) {
	s, _, m := testSupervisor(t, "blocked")
	s.state.ReviewedGaps = []string{"navigation"}
	m.decision = decision{Intent: "delegate", Gap: "navigation", Reason: "body frozen"}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker != nil || s.workers.(*fakeWorkers).calls != 0 || s.state.Phase != "blocked-runner" {
		t.Fatalf("re-delegated integrated gap: %+v", s.state)
	}
}

func TestHostOwnedGapIsNotDelegated(t *testing.T) {
	s, _, m := testSupervisor(t, "bootstrap-complete")
	if err := os.WriteFile(filepath.Join(s.cfg.State, "host-gaps"), []byte("power\nresearch_queue\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.decision = decision{Intent: "delegate", Gap: "power", Reason: "power gap"}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Worker != nil || s.workers.(*fakeWorkers).calls != 0 || s.state.Phase != "holding" {
		t.Fatalf("delegated host-owned gap: %+v", s.state)
	}
}

func TestDecisionAcceptsFencedJSON(t *testing.T) {
	var d decision
	raw := "```json\n{\"intent\":\"hold\",\"item\":\"\",\"count\":0,\"gap\":\"\",\"reason\":\"wait\"}\n```"
	if err := decodeDecision([]byte(raw), &d); err != nil || d.Intent != "hold" {
		t.Fatalf("%v %+v", err, d)
	}
}

func TestFastBuildCompletesWithoutSeeingItRun(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.state.Pending = &pendingAction{Intent: "build", Item: "lab", Target: 1, Tick: 50, Accepted: true}
	s.state.LastAction = "build:lab:1"
	o := observation{Game: gameStatus{Tick: 100}, Job: jobStatus{State: "idle"}, Plan: planStatus{Name: "build", State: "done", Elapsed: 40}}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-complete" {
		t.Fatalf("fast build not credited: %+v", s.state)
	}
	s.state.Pending = &pendingAction{Intent: "build", Item: "lab", Target: 1, Tick: 90, Accepted: true, PreparedAt: s.now()}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending == nil {
		t.Fatal("credited a build plan that began before the order")
	}
}

type refusingGame struct{ fakeGame }

func (r *refusingGame) Call(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name == "job_build" {
		return nil, errors.New("bridge call: exit status 1: crewmate: connect to 127.0.0.1:27016: connection refused")
	}
	return r.fakeGame.Call(ctx, name, arg)
}

func TestRefusedOrderIsDroppedNotStuck(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.game = &refusingGame{fakeGame{plan: "idle"}}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-not-sent" || !s.state.NextDecision.After(s.now()) {
		t.Fatalf("refused order stuck: %+v", s.state)
	}
}

func TestUnacceptedIdleOrderExpires(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.state.Pending = &pendingAction{Intent: "build", Item: "lab", Target: 1, Tick: 50, PreparedAt: s.now().Add(-3 * time.Minute)}
	o := observation{Game: gameStatus{Tick: 100}, Job: jobStatus{State: "idle"}, Plan: planStatus{State: "done", Name: "smelt"}}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-not-sent" {
		t.Fatalf("unaccepted order stuck: %+v", s.state)
	}
}

func TestScienceReflexCraftsThenDelivers(t *testing.T) {
	o := observation{Recipes: recipeStatus{Names: []string{"automation-science-pack"}}}
	o.Probe.CurrentResearch = "automation"
	o.Probe.CurrentIngredients = luaList[string]{"automation-science-pack"}
	o.Probe.Labs = map[string]int{"missing_science_packs": 1}
	d, ok := scienceReflex(o)
	if !ok || d.Intent != "build" || d.Item != "automation-science-pack" {
		t.Fatalf("want craft, got %+v %v", d, ok)
	}
	o.Game.Body.Inventory = luaList[invItem]{{Name: "automation-science-pack", Count: 10}}
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "research" {
		t.Fatalf("want delivery, got %+v %v", d, ok)
	}
	o.Probe.Labs = map[string]int{"working": 1}
	if _, ok := scienceReflex(o); ok {
		t.Fatal("reflex fired while labs are working")
	}
}

func TestScienceReflexServicesExistingLine(t *testing.T) {
	o := observation{Recipes: recipeStatus{Names: []string{"automation-science-pack"}}}
	o.Probe.CurrentResearch = "logistics"
	o.Probe.CurrentIngredients = luaList[string]{"automation-science-pack"}
	o.Probe.Labs = map[string]int{"missing_science_packs": 1}
	o.Probe.Assemblers = luaList[assemblerProbe]{{Recipe: "automation-science-pack", Status: "no_ingredients", ProductsFinished: 11}}
	d, ok := scienceReflex(o)
	if !ok || d.Intent != "upkeep" || d.Item != "automation-science-pack" {
		t.Fatalf("stalled line should be serviced, got %+v %v", d, ok)
	}
	o.Probe.Assemblers[0].Status = "working"
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "hold" {
		t.Fatalf("working line should be given time, got %+v %v", d, ok)
	}
	o.Probe.Assemblers = append(luaList[assemblerProbe]{{Recipe: "automation-science-pack", Status: "no_ingredients"}}, o.Probe.Assemblers...)
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "hold" {
		t.Fatalf("one working assembler should be given time, got %+v %v", d, ok)
	}
	o.Probe.Assemblers[1].Output = 2
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "upkeep" {
		t.Fatalf("packs in assembler should be collected, got %+v %v", d, ok)
	}
	o.Game.Body.Inventory = luaList[invItem]{{Name: "automation-science-pack", Count: 2}}
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "deliver" || d.Count != 2 {
		t.Fatalf("line-made packs should go straight to labs, got %+v %v", d, ok)
	}
	o.Game.Body.Inventory = nil
	o.Probe.Assemblers = nil
	d, ok = scienceReflex(o)
	if !ok || d.Intent != "build" {
		t.Fatalf("without a line, hand crafting remains available, got %+v %v", d, ok)
	}
}

func TestScienceReflexRequestsUpkeep(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	g.probe.CurrentResearch = "logistics"
	g.probe.CurrentIngredients = luaList[string]{"automation-science-pack"}
	g.probe.Labs = map[string]int{"missing_science_packs": 1}
	g.probe.Assemblers = luaList[assemblerProbe]{{Recipe: "automation-science-pack", Status: "no_ingredients"}}
	// The fake recipe list only contains lab; upkeep must still win over model
	// decisions and use the directive request seam.
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending == nil || s.state.Pending.Intent != "upkeep" || g.calls[len(g.calls)-1] != "request" || m.calls != 0 {
		t.Fatalf("upkeep request missing: pending=%+v calls=%v model=%d", s.state.Pending, g.calls, m.calls)
	}
}

func TestFastResearchJobCompletes(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.state.Pending = &pendingAction{Intent: "research", Tick: 50, Accepted: true, PreparedAt: s.now()}
	o := observation{Game: gameStatus{Tick: 100}, Job: jobStatus{State: "idle"}}
	o.Job.LastResearch = &struct {
		Tech    string `json:"tech"`
		Outcome string `json:"outcome"`
		Tick    int    `json:"tick"`
	}{"automation", "researched", 90}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-complete" {
		t.Fatalf("fast research not credited: %+v", s.state)
	}
}

func TestAcceptedOrderThatNeverRanExpires(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.state.Pending = &pendingAction{Intent: "build", Item: "small-electric-pole", Target: 3, Before: 1, Tick: 50, Accepted: true, PreparedAt: s.now().Add(-4 * time.Minute)}
	o := observation{Game: gameStatus{Tick: 100}, Job: jobStatus{State: "idle"}, Plan: planStatus{State: "done", Name: "salvage"}}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-not-run" {
		t.Fatalf("stuck: %+v", s.state)
	}
}

func TestPlacedCountCompletesBuild(t *testing.T) {
	s, _, _ := testSupervisor(t, "bootstrap-complete")
	s.state.Pending = &pendingAction{Intent: "build", Item: "small-electric-pole", Target: 3, PlacedBefore: 1, Tick: 50, Accepted: true, PreparedAt: s.now()}
	o := observation{Game: gameStatus{Tick: 100}, Job: jobStatus{State: "idle"}}
	o.Probe.Placed = map[string]int{"small-electric-pole": 4}
	if err := s.checkPending(o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-complete" {
		t.Fatalf("placement not credited: %+v", s.state)
	}
}

func TestHostPlanIsObservedNotLatched(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	if err := os.WriteFile(filepath.Join(s.cfg.State, "host-plans"), []byte("red-science\n"), 0600); err != nil {
		t.Fatal(err)
	}
	g.plan, g.planName = "running", "red-science"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.OwnerBlocked || s.state.Phase != "host-plan-running" {
		t.Fatalf("host plan latched: %+v", s.state)
	}
}

func TestScienceReflexSkipsPacksLabsAlreadyHold(t *testing.T) {
	var o observation
	o.Probe.CurrentResearch = "electric-energy-distribution-1"
	o.Probe.CurrentIngredients = luaList[string]{"automation-science-pack", "logistic-science-pack"}
	o.Probe.Labs = map[string]int{"missing_science_packs": 2}
	o.Probe.LabPacks = map[string]int{"automation-science-pack": 60}
	o.Probe.Assemblers = luaList[assemblerProbe]{{Recipe: "automation-science-pack", Status: "item_ingredient_shortage"}}
	o.Recipes.Names = []string{"automation-science-pack", "logistic-science-pack"}
	d, ok := scienceReflex(o)
	if !ok || d.Intent != "build" || d.Item != "logistic-science-pack" {
		t.Fatalf("reflex should work on the missing green pack, got %+v %v", d, ok)
	}
}
