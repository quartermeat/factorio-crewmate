package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type gameClient interface {
	Call(context.Context, string, any) (json.RawMessage, error)
	Probe(context.Context) (victoryProbe, error)
}

type bridgeClient struct{ cfg config }

func (b *bridgeClient) invoke(ctx context.Context, args ...string) ([]byte, error) {
	password, err := os.ReadFile(filepath.Join(b.cfg.Campaign, "rcon-password"))
	if err != nil {
		return nil, fmt.Errorf("read campaign RCON password: %w", err)
	}
	if len(strings.TrimSpace(string(password))) == 0 {
		return nil, fmt.Errorf("empty campaign RCON password")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.cfg.Bridge, append([]string{"-rcon", "127.0.0.1:27016"}, args...)...)
	cmd.Env = append(os.Environ(), "CREWMATE_RCON_PASSWORD="+strings.TrimSpace(string(password)))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("bridge %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func (b *bridgeClient) Call(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	args := []string{"call", name}
	if arg != nil {
		encoded, err := json.Marshal(arg)
		if err != nil {
			return nil, err
		}
		args = append(args, string(encoded))
	}
	out, err := b.invoke(ctx, args...)
	if err != nil {
		return nil, err
	}
	if !json.Valid(out) {
		return nil, fmt.Errorf("invalid JSON from %s", name)
	}
	return out, nil
}

// This command is fixed and read-only. Model text never reaches the console.
const victoryProbeCommand = `/sc local f=game.forces.player local p={} for _,v in pairs(f.platforms or {}) do if v.valid then p[#p+1]={name=v.name,location=v.space_location and v.space_location.name or "in-transit"} end end local done={} for n,t in pairs(f.technologies) do if t.researched then done[#done+1]=n end end table.sort(done) rcon.print(helpers.table_to_json({tick=game.tick,seed=game.surfaces.nauvis.map_gen_settings.seed,speed=game.speed,finished=game.finished,continuing=game.finished_but_continuing,platforms=p,rockets=f.rockets_launched,space_age=script.active_mods["space-age"]~=nil,queue=#(f.research_queue or {}),current_research=f.current_research and f.current_research.name or "",researched=done}))`

type victoryProbe struct {
	Tick            int               `json:"tick"`
	Seed            uint32            `json:"seed"`
	Speed           float64           `json:"speed"`
	Finished        bool              `json:"finished"`
	Continuing      bool              `json:"continuing"`
	SpaceAge        bool              `json:"space_age"`
	Rockets         int               `json:"rockets"`
	Queue           int               `json:"queue"`
	CurrentResearch string            `json:"current_research"`
	Researched      luaList[string]   `json:"researched"`
	Platforms       luaList[platform] `json:"platforms"`
}

type platform struct {
	Name     string `json:"name"`
	Location string `json:"location"`
}

// luaList decodes a JSON array, also accepting the {} and null that
// helpers.table_to_json emits for an empty Lua table.
type luaList[T any] []T

func (l *luaList[T]) UnmarshalJSON(b []byte) error {
	t := bytes.TrimSpace(b)
	if bytes.Equal(t, []byte("{}")) || bytes.Equal(t, []byte("null")) {
		*l = nil
		return nil
	}
	var v []T
	if err := json.Unmarshal(t, &v); err != nil {
		return err
	}
	*l = v
	return nil
}

func (b *bridgeClient) Probe(ctx context.Context) (victoryProbe, error) {
	var p victoryProbe
	out, err := b.invoke(ctx, "exec", victoryProbeCommand)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return p, fmt.Errorf("victory probe: %w", err)
	}
	return p, nil
}

type modelClient interface {
	Decide(context.Context, observation) (decision, error)
}
type claudeClient struct{ binary, scratch string }

const decisionPrompt = `You are the standing engineering project manager for one fair Factorio Space Age campaign. Pursue the solar system edge and verified engine victory. The game body performs work through scripted jobs; your decision only starts one job or requests one implementation gap. Never propose cheats, teleport, console mutation, a new world, or moving another game's processes. Choose the first concrete unmet prerequisite based on this observation. If the available job API cannot do it, select a gap for a supervised coding worker. Do not repeat an action whose target is already met. The observation's local_work lists existing local code and prior work; prefer gaps that reuse it. When bootstrap_blocked is true the runner still owns the game: only hold or delegate are allowed, so diagnose the runner's blocker from campaign, plan and body telemetry and delegate the matching gap (navigation for a body that cannot move or reach resources). A gap listed in reviewed_gaps is already integrated and only awaits deployment: hold instead of delegating it again. Return exactly one JSON object with keys intent, item, count, gap, reason. intent is hold, build, research, or delegate. build means existing Crew job_build for one real unlocked recipe; count is 1..100 and means an additional quantity for smelting, a pocket target for hand crafting, or a placement quantity for buildable entities. research means feed the existing queue only. delegate gap is one of power, research_queue, automation, space_travel, victory_evidence, navigation. hold means wait or report a blocker. Keep reason short and concrete. JSON only.`

func (c *claudeClient) Decide(ctx context.Context, o observation) (decision, error) {
	input, err := json.Marshal(o)
	if err != nil {
		return decision{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	workdir, err := os.MkdirTemp("", "factorio-victory-claude-")
	if err != nil {
		return decision{}, err
	}
	defer os.RemoveAll(workdir)
	cmd := exec.CommandContext(ctx, c.binary, "-p", "--restricted", "--safe-mode", "--strict-mcp-config", "--tools", "", "--disable-slash-commands", "--no-session-persistence", "--output-format", "text", "--system-prompt", decisionPrompt)
	cmd.Dir = workdir
	cmd.Stdin = strings.NewReader(string(input))
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.Contains(name, "RCON") || strings.HasPrefix(name, "CREWMATE_") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	out, err := cmd.Output()
	if err != nil {
		return decision{}, fmt.Errorf("Claude decision: %w", err)
	}
	var d decision
	if err := decodeDecision(out, &d); err != nil {
		return decision{}, err
	}
	d.Reason = clip(d.Reason, 300)
	return d, nil
}

func decodeDecision(raw []byte, out *decision) error {
	trimmed := strings.TrimSpace(string(raw))
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("invalid Claude decision: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("extra Claude output")
	}
	return nil
}

// clip shortens display-only text to at most n bytes on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
