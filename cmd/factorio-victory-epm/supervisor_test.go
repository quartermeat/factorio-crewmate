package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeGame struct {
	job        string
	plan       string
	planName   string
	planStep   int
	planDoing  string
	itemCount  int
	calls      []string
	failAction bool
	probe      victoryProbe
	requestArg any
}

func (f *fakeGame) Call(_ context.Context, name string, arg any) (json.RawMessage, error) {
	f.calls = append(f.calls, name)
	if name == "request" {
		f.requestArg = arg
	}
	if name == "job_build" {
		if f.failAction {
			return nil, errors.New("reply lost")
		}
		f.job = "running"
		return json.RawMessage(`{}`), nil
	}
	if name == "job_stop" {
		f.job = "idle"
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
		return json.RawMessage(fmt.Sprintf(`{"state":%q,"name":%q,"step":%d,"doing":%q}`, f.plan, f.planName, f.planStep, f.planDoing)), nil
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
	if err := s.checkPending(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-complete" {
		t.Fatalf("fast build not credited: %+v", s.state)
	}
	s.state.Pending = &pendingAction{Intent: "build", Item: "lab", Target: 1, Tick: 90, Accepted: true, PreparedAt: s.now()}
	if err := s.checkPending(context.Background(), o); err != nil {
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
	if err := s.checkPending(context.Background(), o); err != nil {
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

func TestWorkingScienceLineExpandsLabs(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	g.probe.CurrentResearch = "logistics-2"
	g.probe.CurrentIngredients = luaList[string]{"logistic-science-pack"}
	g.probe.Labs = map[string]int{"missing_science_packs": 1}
	g.probe.Placed = map[string]int{"lab": 4}
	g.probe.Assemblers = luaList[assemblerProbe]{{Recipe: "logistic-science-pack", Status: "working"}}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	arg, ok := g.requestArg.(map[string]any)
	if !ok || arg["directive"] != "lab-expand" || g.calls[len(g.calls)-1] != "request" || m.calls != 0 {
		t.Fatalf("lab expansion request missing: arg=%v calls=%v model=%d", g.requestArg, g.calls, m.calls)
	}
	if s.state.Pending == nil || s.state.Pending.Intent != "expand" || s.state.Pending.PlacedBefore != 4 {
		t.Fatalf("lab expansion not tracked: %+v", s.state)
	}
	// A completed plan must have both verified itself and raised the lab count.
	g.probe.Placed["lab"] = 5
	o := observation{Game: gameStatus{Tick: 200}, Job: jobStatus{State: "idle"},
		Plan: planStatus{Name: "lab-expand", State: "done", Elapsed: 80}, Probe: g.probe}
	if err := s.checkPending(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "action-complete" {
		t.Fatalf("completed lab expansion not credited: %+v", s.state)
	}
}

func TestLabExpansionCapAndFailureBackoff(t *testing.T) {
	s, g, m := testSupervisor(t, "bootstrap-complete")
	m.decision = decision{Intent: "hold", Reason: "science line producing"}
	g.probe.CurrentResearch = "logistics-2"
	g.probe.CurrentIngredients = luaList[string]{"logistic-science-pack"}
	g.probe.Assemblers = luaList[assemblerProbe]{{Recipe: "logistic-science-pack", Status: "working"}}
	g.probe.Placed = map[string]int{"lab": maxLabRow}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g.requestArg != nil || s.state.Phase != "line-working" {
		t.Fatalf("expanded beyond cap: %+v", s.state)
	}
	g.probe.Placed["lab"] = 4
	s.state.Pending = &pendingAction{Intent: "expand", PlacedBefore: 4, Tick: 100, Accepted: true, PreparedAt: s.now()}
	s.state.LastAction = "expand::4"
	failed := observation{Game: gameStatus{Tick: 200}, Job: jobStatus{State: "idle"},
		Plan: planStatus{Name: "lab-expand", State: "failed", Error: "blocked site", Elapsed: 80}}
	if err := s.checkPending(context.Background(), failed); err != nil {
		t.Fatal(err)
	}
	if s.state.FailedAction != "expand::4" || s.state.Pending != nil {
		t.Fatalf("lab expansion failure not remembered: %+v", s.state)
	}
	s.state.NextDecision = time.Time{}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g.requestArg != nil || s.state.Phase != "line-working" {
		t.Fatalf("retried failed lab row: %+v", s.state)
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
	if err := s.checkPending(context.Background(), o); err != nil {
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
	if err := s.checkPending(context.Background(), o); err != nil {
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
	if err := s.checkPending(context.Background(), o); err != nil {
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

func TestStalledActionStopsAndBacksOff(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	s.cfg.StallWindow = 15 * time.Minute
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.plan, g.planName, g.planStep, g.planDoing = "running", "smelt", 45, "waiting for plates"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(15 * time.Minute)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.FailedAction != "build:lab:1" || s.state.Phase != "blocked-action" || s.state.NextDecision.Before(clock) {
		t.Fatalf("stall not failed: %+v", s.state)
	}
	if want := "no progress for 15m at plan smelt step 45/0 doing waiting for plates"; s.state.LastOutcome != want {
		t.Fatalf("outcome %q", s.state.LastOutcome)
	}
	stops := 0
	for _, call := range g.calls {
		if call == "job_stop" {
			stops++
		}
	}
	if stops != 1 {
		t.Fatalf("job_stop calls: %d", stops)
	}
}

func TestProgressResetsStallClock(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	s.cfg.StallWindow = 15 * time.Minute
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.plan, g.planName, g.planStep = "running", "smelt", 45
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(14 * time.Minute)
	g.planStep = 46
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(14 * time.Minute)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending == nil || s.state.Phase != "observing-action" || !s.state.LastProgressAt.Equal(clock.Add(-14*time.Minute)) {
		t.Fatalf("progress did not reset clock: %+v", s.state)
	}
	clock = clock.Add(time.Minute)
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Pending != nil || s.state.Phase != "blocked-action" {
		t.Fatalf("stall did not recur: %+v", s.state)
	}
}

func TestHostPlanStallDoesNotStop(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	if err := os.WriteFile(filepath.Join(s.cfg.State, "host-plans"), []byte("red-science\n"), 0600); err != nil {
		t.Fatal(err)
	}
	g.plan, g.planName, g.planStep, g.planDoing = "running", "red-science", 8, "waiting for gear wheels"
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	other := *s
	other.state = state{}
	if err := other.load(); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(15 * time.Minute)
	if err := other.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if other.state.Phase != "host-plan-stalled" || other.state.OwnerBlocked || other.state.Pending != nil || other.state.LastProgressAt.IsZero() {
		t.Fatalf("host stall: %+v", other.state)
	}
	for _, call := range g.calls {
		if call == "job_stop" {
			t.Fatal("stopped host plan")
		}
	}
}

func TestResearchStatusAndTechsPerHour(t *testing.T) {
	s, g, _ := testSupervisor(t, "bootstrap-complete")
	clock := time.Unix(10000, 0)
	s.now = func() time.Time { return clock }
	g.probe.CurrentResearch = "automation"
	g.probe.ResearchProgress = 0.1234
	g.probe.Researched = luaList[string]{"a"}
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(2 * time.Hour)
	g.probe.Researched = luaList[string]{"a", "b", "c"}
	g.probe.ResearchProgress = 0.5
	if err := s.step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.state.Research.Name != "automation" || s.state.Research.ProgressPct != 50 || s.state.TechsResearched != 3 || s.state.TechsPerHour != 1 {
		t.Fatalf("research status: %+v", s.state)
	}
	other := *s
	other.state = state{}
	if err := other.load(); err != nil {
		t.Fatal(err)
	}
	if other.state.TechsPerHour != 1 || len(other.state.TechSamples) != 2 {
		t.Fatalf("samples lost: %+v", other.state)
	}
	clock = clock.Add(7 * time.Hour)
	other.recordResearch(g.probe)
	if other.state.TechsPerHour != 0 {
		t.Fatalf("stale sample counted: %v", other.state.TechsPerHour)
	}
	windowEnd := time.Unix(0, 0).Add(8 * time.Hour)
	rate := techsPerHour([]techSample{{At: windowEnd.Add(-8 * time.Hour), Count: 0}, {At: windowEnd.Add(-3 * time.Hour), Count: 5}, {At: windowEnd, Count: 5}}, windowEnd)
	if rate != float64(5)/6 {
		t.Fatalf("rolling six-hour rate: %v", rate)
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

func TestPairedPacksIgnoresLabsMissingTheOtherPack(t *testing.T) {
	p := victoryProbe{
		CurrentIngredients: luaList[string]{"automation-science-pack", "logistic-science-pack"},
		LabPacks:           map[string]int{"automation-science-pack": 85, "logistic-science-pack": 19},
		LabInventories: luaList[map[string]any]{
			{"automation-science-pack": 83.0, "powered": true},
			{"logistic-science-pack": 10.0, "powered": true},
			{"automation-science-pack": 4.0, "logistic-science-pack": 12.0, "powered": true},
		},
	}
	if got := pairedPacks(p, "automation-science-pack"); got != 4 {
		t.Fatalf("red paired = %d, want 4", got)
	}
	if got := pairedPacks(p, "logistic-science-pack"); got != 12 {
		t.Fatalf("green paired = %d, want 12", got)
	}
	o := observation{Probe: p}
	o.Probe.CurrentResearch = "automation-2"
	o.Probe.Labs = map[string]int{"missing_science_packs": 2}
	o.Recipes.Names = []string{"automation-science-pack", "logistic-science-pack"}
	d, ok := scienceReflex(o)
	if !ok || d.Intent != "build" || d.Item != "automation-science-pack" {
		t.Fatalf("reflex should craft red for the green labs, got %+v", d)
	}
}

func TestScienceReflexCraftsTheMissingPackFirst(t *testing.T) {
	o := observation{}
	o.Probe.CurrentResearch = "advanced-material-processing"
	o.Probe.CurrentIngredients = luaList[string]{"automation-science-pack", "logistic-science-pack"}
	o.Probe.Labs = map[string]int{"missing_science_packs": 5}
	o.Probe.LabPacks = map[string]int{"automation-science-pack": 192}
	o.Probe.LabInventories = luaList[map[string]any]{{"automation-science-pack": 83.0, "powered": true}, {"automation-science-pack": 30.0, "powered": true}}
	o.Recipes.Names = []string{"automation-science-pack", "logistic-science-pack"}
	d, ok := scienceReflex(o)
	if !ok || d.Item != "logistic-science-pack" {
		t.Fatalf("labs full of red need green first, got %+v", d)
	}
}
