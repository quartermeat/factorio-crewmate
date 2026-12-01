package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Campaign is deliberately a short, explicit sequence. The mod still does every
// action on its own tick handler; this supervisor only starts the next directive
// after observing the previous one's physical result.
type Campaign struct {
	Daemon     *Daemon
	StatusPath string
	// Resume continues a campaign whose bootstrap milestones were already
	// verified in this session's world. It never repeats or skips one.
	Resume bool
}

// checkCampaignResume allows resuming only a save inside this campaign's own
// sessions directory, and only after the bootstrap was verified there.
func checkCampaignResume(data, save string) error {
	if save == "" {
		return fmt.Errorf("-resume needs -save")
	}
	sessions, err := filepath.Abs(filepath.Join(data, "sessions"))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(save)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(sessions, abs); err != nil || strings.HasPrefix(rel, "..") || !strings.HasSuffix(abs, ".zip") {
		return fmt.Errorf("-resume save must be a .zip inside %s", sessions)
	}
	previous, err := readCampaignStatus(filepath.Join(data, "campaign-status.json"))
	if err != nil {
		return fmt.Errorf("-resume needs the previous campaign status: %w", err)
	}
	if previous.State != "bootstrap-complete" && previous.State != "resumed" {
		return fmt.Errorf("-resume refused: previous campaign state is %q, not bootstrap-complete", previous.State)
	}
	return nil
}

func readCampaignStatus(path string) (campaignStatus, error) {
	var status campaignStatus
	raw, err := os.ReadFile(path)
	if err != nil {
		return status, err
	}
	return status, json.Unmarshal(raw, &status)
}

type campaignMilestone struct {
	Name       string
	Directive  string
	Item       string
	Gain       int
	Parameters map[string]any
}

var campaignMilestones = []campaignMilestone{
	{Name: "coal by hand", Directive: "mine-coal", Item: "coal", Gain: 20},
	{Name: "iron plates from a furnace", Directive: "smelt", Item: "iron-plate", Gain: 10,
		Parameters: map[string]any{"ore": "iron-ore", "plate": "iron-plate"}},
	{Name: "copper plates from a furnace", Directive: "smelt", Item: "copper-plate", Gain: 10,
		Parameters: map[string]any{"ore": "copper-ore", "plate": "copper-plate"}},
}

type campaignPlan struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Step  int    `json:"step"`
	Steps int    `json:"steps"`
	Doing string `json:"doing"`
	Error string `json:"error"`
}

type campaignStatus struct {
	State      string       `json:"state"`
	Milestone  string       `json:"milestone,omitempty"`
	Completed  []string     `json:"completed"`
	Item       string       `json:"item,omitempty"`
	Before     int          `json:"before,omitempty"`
	Current    int          `json:"current,omitempty"`
	Target     int          `json:"target,omitempty"`
	GameTick   int          `json:"game_tick,omitempty"`
	Plan       campaignPlan `json:"plan"`
	Error      string       `json:"error,omitempty"`
	ObservedAt time.Time    `json:"observed_at"`
}

type campaignBody struct {
	Tick int `json:"tick"`
	Body struct {
		Missing   bool `json:"missing"`
		Inventory []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"inventory"`
	} `json:"body"`
}

func (b campaignBody) count(item string) int {
	total := 0
	for _, carried := range b.Body.Inventory {
		if carried.Name == item {
			total += carried.Count
		}
	}
	return total
}

func (c *Campaign) write(status campaignStatus) error {
	status.ObservedAt = time.Now().UTC()
	encoded, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	// A reader must see either the old observation or the whole new one.
	temp, err := os.CreateTemp(filepath.Dir(c.StatusPath), ".campaign-status-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(append(encoded, '\n')); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), c.StatusPath)
}

func (c *Campaign) Run(stop <-chan struct{}) {
	if c.Resume {
		c.resume(stop)
		return
	}
	status := campaignStatus{State: "connecting", Completed: []string{}}
	if err := c.write(status); err != nil {
		fmt.Fprintf(os.Stderr, "crewmate campaign: status write: %v\n", err)
		return
	}
	game, err := c.connect(stop)
	if err != nil {
		c.fail(&status, err)
		return
	}
	defer game.client.(*RCON).Close()
	if _, err := game.Call("summon", nil); err != nil {
		c.fail(&status, fmt.Errorf("summon: %w", err))
		return
	}
	for _, milestone := range campaignMilestones {
		if err := c.runMilestone(game, stop, &status, milestone); err != nil {
			c.fail(&status, err)
			return
		}
	}
	status.State = "bootstrap-complete"
	status.Milestone, status.Item, status.Plan = "", "", campaignPlan{}
	if err := c.write(status); err != nil {
		fmt.Fprintf(os.Stderr, "crewmate campaign: status write: %v\n", err)
	}
	fmt.Fprintln(os.Stderr, "crewmate campaign: three physical bootstrap milestones verified; victory remains open")
}

// resume reconnects to a reloaded world and reports the verified bootstrap as
// complete again, so the standing EPM continues. Crew's own jobs and plans
// live in the save and carry on by themselves.
func (c *Campaign) resume(stop <-chan struct{}) {
	previous, err := readCampaignStatus(c.StatusPath)
	if err != nil {
		c.fail(&campaignStatus{Completed: []string{}}, fmt.Errorf("resume: %w", err))
		return
	}
	status := campaignStatus{State: "connecting", Completed: previous.Completed}
	if status.Completed == nil {
		status.Completed = []string{}
	}
	if err := c.write(status); err != nil {
		fmt.Fprintf(os.Stderr, "crewmate campaign: status write: %v\n", err)
		return
	}
	game, err := c.connect(stop)
	if err != nil {
		c.fail(&status, err)
		return
	}
	defer game.client.(*RCON).Close()
	raw, err := game.Call("status", nil)
	if err != nil {
		c.fail(&status, fmt.Errorf("resume status: %w", err))
		return
	}
	var body campaignBody
	if err := json.Unmarshal(raw, &body); err != nil {
		c.fail(&status, fmt.Errorf("resume status: %w", err))
		return
	}
	if body.Tick < previous.GameTick {
		c.fail(&status, fmt.Errorf("resumed world is at tick %d, before the verified tick %d", body.Tick, previous.GameTick))
		return
	}
	status.State, status.GameTick = "bootstrap-complete", body.Tick
	if err := c.write(status); err != nil {
		fmt.Fprintf(os.Stderr, "crewmate campaign: status write: %v\n", err)
	}
	fmt.Fprintf(os.Stderr, "crewmate campaign: resumed at tick %d; bootstrap already verified\n", body.Tick)
}

func (c *Campaign) connect(stop <-chan struct{}) (*Game, error) {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-stop:
			return nil, fmt.Errorf("server stopped before campaign connected")
		default:
		}
		game, err := c.Daemon.connect()
		if err == nil {
			return game, nil
		}
		select {
		case <-stop:
			return nil, fmt.Errorf("server stopped before campaign connected")
		case <-time.After(time.Second):
		}
	}
	return nil, fmt.Errorf("RCON did not become ready within one minute")
}

func (c *Campaign) observe(game *Game, item string) (campaignBody, campaignPlan, error) {
	var body campaignBody
	raw, err := game.Call("status", nil)
	if err != nil {
		return body, campaignPlan{}, err
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return body, campaignPlan{}, err
	}
	if body.Body.Missing {
		return body, campaignPlan{}, fmt.Errorf("Crew has no body while checking %s", item)
	}
	var plan campaignPlan
	raw, err = game.Call("plan_status", nil)
	if err != nil {
		return body, plan, err
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return body, plan, err
	}
	return body, plan, nil
}

func (c *Campaign) runMilestone(game *Game, stop <-chan struct{}, status *campaignStatus, milestone campaignMilestone) error {
	body, plan, err := c.observe(game, milestone.Item)
	if err != nil {
		return err
	}
	if plan.State == "running" {
		return fmt.Errorf("another plan is already running: %s", plan.Name)
	}
	before := body.count(milestone.Item)
	target := before + milestone.Gain
	parameters := map[string]any{}
	for key, value := range milestone.Parameters {
		parameters[key] = value
	}
	if milestone.Directive == "mine-coal" {
		parameters["amount"] = target
	} else {
		parameters["count"] = target
	}
	status.State, status.Milestone, status.Item = "starting", milestone.Name, milestone.Item
	status.Before, status.Current, status.Target, status.GameTick = before, before, target, body.Tick
	status.Plan = plan
	if err := c.write(*status); err != nil {
		return err
	}
	if err := c.Daemon.start(game, milestone.Directive, parameters, false); err != nil {
		return fmt.Errorf("%s: %w", milestone.Name, err)
	}
	fmt.Fprintf(os.Stderr, "crewmate campaign: started %s; %s %d -> %d\n", milestone.Name, milestone.Item, before, target)
	deadline := time.NewTimer(15 * time.Minute)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return fmt.Errorf("server stopped during %s", milestone.Name)
		case <-deadline.C:
			return fmt.Errorf("%s exceeded 15 minutes; plan left in game for inspection", milestone.Name)
		case <-ticker.C:
		}
		body, plan, err = c.observe(game, milestone.Item)
		if err != nil {
			return fmt.Errorf("%s observation: %w", milestone.Name, err)
		}
		status.State, status.Current, status.GameTick, status.Plan = "running", body.count(milestone.Item), body.Tick, plan
		if err := c.write(*status); err != nil {
			return err
		}
		complete, err := milestoneResult(milestone, plan, status.Current, target)
		if err != nil {
			return err
		}
		if complete {
			status.Completed = append(status.Completed, milestone.Name)
			status.State = "milestone-complete"
			if err := c.write(*status); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "crewmate campaign: verified %s at tick %d (%s=%d)\n", milestone.Name, body.Tick, milestone.Item, status.Current)
			return nil
		}
	}
}

func milestoneResult(milestone campaignMilestone, plan campaignPlan, current, target int) (bool, error) {
	if plan.Name != milestone.Directive {
		return false, fmt.Errorf("%s plan replaced by %q", milestone.Name, plan.Name)
	}
	switch plan.State {
	case "running":
		return false, nil
	case "done":
		if current < target {
			return false, fmt.Errorf("%s reported done, but %s is %d; need %d", milestone.Name, milestone.Item, current, target)
		}
		return true, nil
	default:
		return false, fmt.Errorf("%s plan %s: %s", milestone.Name, plan.State, plan.Error)
	}
}

func (c *Campaign) fail(status *campaignStatus, err error) {
	status.State, status.Error = "blocked", err.Error()
	if writeErr := c.write(*status); writeErr != nil {
		fmt.Fprintf(os.Stderr, "crewmate campaign: status write: %v\n", writeErr)
	}
	fmt.Fprintf(os.Stderr, "crewmate campaign: blocked: %v\n", err)
}
