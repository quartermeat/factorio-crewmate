package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The game cannot read the directive files, so /crew do leaves a request behind
// and this picks it up. It is a plain polling loop on purpose: giving a directive
// from inside the game costs nothing but the electricity, and never needs a model
// in the middle of it.
type Daemon struct {
	Address       string
	Password      string
	Directives    string
	Personalities string
	Interval      time.Duration
	pendingQueue  []string
	Mu            sync.Mutex // protects pendingQueue
}

func (d *Daemon) Run(stop <-chan struct{}) {
	interval := d.Interval
	if interval == 0 {
		interval = 2 * time.Second
	}
	for {
		select {
		case <-stop:
			return
		default:
		}
		game, err := d.connect()
		if err != nil {
			select {
			case <-stop:
				return
			case <-time.After(interval):
				continue
			}
		}
		d.serve(game, stop, interval)
	}
}

func (d *Daemon) connect() (*Game, error) {
	client, err := Dial(d.Address, d.Password, 5*time.Second)
	if err != nil {
		return nil, err
	}
	game := &Game{client: client}
	if err := d.publishCatalogue(game); err != nil {
		client.Close()
		return nil, err
	}
	return game, nil
}

// Tell the game what it can be asked for, so /crew do can list directives
// without the mod ever touching a file.
func (d *Daemon) publishCatalogue(game *Game) error {
	known, err := LoadDirectives(d.Directives)
	if err != nil {
		return err
	}
	listed := make([]map[string]any, 0, len(known))
	for _, directive := range known {
		listed = append(listed, map[string]any{
			"name":  directive.Name,
			"title": directive.Title,
			// Layout belongs in blueprints, so a directive that carries one is
			// the kind of build to offer first; the game can say so in its list
			// without reading a file.
			"blueprint": directive.Blueprint != "",
			"requires":  directive.Requires,
		})
	}
	if _, err := game.Call("set_catalogue", map[string]any{"directives": listed}); err != nil {
		return err
	}

	people, err := LoadPersonalities(d.Personalities)
	if err == nil && len(people) > 0 {
		crew := make([]*Personality, 0, len(people))
		for _, person := range people {
			crew = append(crew, person)
		}
		if _, err := game.Call("set_personalities", map[string]any{"personalities": crew}); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "crewmate: watching for /crew do, %d directives and %d personalities loaded\n",
		len(listed), len(people))
	d.warnIfModMoved(game)
	return nil
}

// A running server holds the mod version it loaded. Bump the mod on disk without
// restarting and every client refuses to join -- it sees a version the server has
// never heard of and goes looking for it on the mod portal, forever. The symptom
// is a sync loop that says nothing about the cause, so say it here.
func (d *Daemon) warnIfModMoved(game *Game) {
	running, err := game.client.Exec(`/sc rcon.print(script.active_mods["crewmate"] or "")`)
	if err != nil {
		return
	}
	running = strings.TrimSpace(running)

	contents, err := os.ReadFile(filepath.Join(filepath.Dir(d.Directives), "mod", "info.json"))
	if err != nil {
		return
	}
	var info struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(contents, &info) != nil || info.Version == "" || running == "" {
		return
	}
	if info.Version != running {
		fmt.Fprintf(os.Stderr,
			"crewmate: WARNING the mod on disk is %s but this server is running %s -- "+
				"clients will fail to join and sit in a mod sync loop. Restart the server.\n",
			info.Version, running)
	}
}

func (d *Daemon) serve(game *Game, stop <-chan struct{}, interval time.Duration) {
	defer func() {
		if closer, ok := game.client.(*RCON); ok {
			closer.Close()
		}
	}()
	for {
		select {
		case <-stop:
			return
		case <-time.After(interval):
		}

		raw, err := game.Call("take_requests", nil)
		if err != nil {
			return // the server has probably gone; Run will reconnect
		}
		var pending struct {
			Requests []struct {
				Directive  string         `json:"directive"`
				Player     string         `json:"player"`
				Standing   bool           `json:"standing"`
				Parameters map[string]any `json:"parameters"`
			} `json:"requests"`
		}
		if err := json.Unmarshal(raw, &pending); err != nil {
			continue
		}
		for _, request := range pending.Requests {
			if err := d.start(game, request.Directive, request.Parameters, request.Standing); err != nil {
				// Deferring automatic work because something is already running
				// is the system behaving, not a failure worth interrupting for.
				if request.Standing && strings.Contains(err.Error(), "busy with") {
					continue
				}
				fmt.Fprintf(os.Stderr, "crewmate: %s: %v\n", request.Directive, err)
				game.Call("say", map[string]any{"message": "I cannot do that: " + err.Error(), "kind": "error", "key": "request:" + request.Directive})
				// A job waiting on this directive should hear that it will never run.
				game.Call("job_blocked", map[string]any{"message": err.Error()})
			}
		}
	}
}

func (d *Daemon) start(game *Game, name string, overrides map[string]any, automatic bool) error {
	known, err := LoadDirectives(d.Directives)
	if err != nil {
		return err
	}
	chosen, found := known[name]
	if !found {
		return fmt.Errorf("I do not know a directive called %q", name)
	}

	spot, err := chosen.FindAnchor(game, nil)
	if err != nil {
		return err
	}
	payload, err := chosen.CompileWith(spot, overrides, known)
	if err != nil {
		return err
	}
	payload["automatic"] = automatic
	if _, err := game.Call("run_plan", payload); err != nil {
		return err
	}
	return nil
}
