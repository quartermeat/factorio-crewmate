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
const victoryProbeCommand = `/sc local f=game.forces.player local p={} for _,v in pairs(f.platforms or {}) do if v.valid then p[#p+1]={name=v.name,location=v.space_location and v.space_location.name or "in-transit"} end end local done={} for n,t in pairs(f.technologies) do if t.researched then done[#done+1]=n end end table.sort(done) local pl={} local lb={} local lp={} local lv={} local as={} local st={} for k,v in pairs(defines.entity_status) do st[v]=k end for _,e in pairs(game.surfaces.nauvis.find_entities_filtered{force=f,type={"lab","boiler","generator","offshore-pump","furnace","assembling-machine","mining-drill","electric-pole","container","inserter","transport-belt","rocket-silo","solar-panel","accumulator","pipe"}}) do pl[e.name]=(pl[e.name] or 0)+1 if e.type=="lab" then local k=st[e.status] or "unknown" lb[k]=(lb[k] or 0)+1 if e.status~=defines.entity_status.no_power then local li={}  for _,n in pairs{"automation-science-pack","logistic-science-pack","military-science-pack","chemical-science-pack","production-science-pack","utility-science-pack","space-science-pack"} do local c=e.get_item_count(n) if c>0 then lp[n]=(lp[n] or 0)+c li[n]=c end end li.powered=true lv[#lv+1]=li end elseif e.type=="assembling-machine" then local r=e.get_recipe() if r then as[#as+1]={recipe=r.name,status=st[e.status] or "unknown",products_finished=e.products_finished,output=e.get_output_inventory() and e.get_output_inventory().get_item_count(r.name) or 0} end end end local ci={} if f.current_research then for _,i in pairs(f.current_research.research_unit_ingredients) do ci[#ci+1]=i.name end end local av={} for n,t in pairs(f.technologies) do if not t.researched and t.enabled then local ok=true for _,q in pairs(t.prerequisites) do if not q.researched then ok=false end end if ok then local tr=t.prototype.research_trigger local d={name=n} if tr then d.trigger=tr.type d.item=tr.item and (type(tr.item)=="table" and tr.item.name or tr.item) or nil d.count=tr.count else d.units=t.research_unit_count local ing={} for _,i in pairs(t.research_unit_ingredients) do ing[#ing+1]=i.name end d.ingredients=ing end av[#av+1]=d end end end rcon.print(helpers.table_to_json({tick=game.tick,seed=game.surfaces.nauvis.map_gen_settings.seed,speed=game.speed,finished=game.finished,continuing=game.finished_but_continuing,platforms=p,rockets=f.rockets_launched,space_age=script.active_mods["space-age"]~=nil,queue=#(f.research_queue or {}),current_research=f.current_research and f.current_research.name or "",research_progress=f.research_progress,current_ingredients=ci,researched=done,available=av,placed=pl,labs=lb,lab_packs=lp,lab_inventories=lv,assemblers=as}))`

type victoryProbe struct {
	Tick            int     `json:"tick"`
	Seed            uint32  `json:"seed"`
	Speed           float64 `json:"speed"`
	Finished        bool    `json:"finished"`
	Continuing      bool    `json:"continuing"`
	SpaceAge        bool    `json:"space_age"`
	Rockets         int     `json:"rockets"`
	Queue           int     `json:"queue"`
	CurrentResearch string  `json:"current_research"`
	// LabInventories holds each powered lab's science packs (plus "powered").
	LabInventories     luaList[map[string]any] `json:"lab_inventories"`
	ResearchProgress   float64                 `json:"research_progress"`
	CurrentIngredients luaList[string]         `json:"current_ingredients"`
	Researched         luaList[string]         `json:"researched"`
	Available          luaList[availableTech]  `json:"available"`
	// Placed counts player-force buildings on Nauvis by name; Labs counts labs
	// by entity status (working, no_power, missing_science_packs, ...).
	Placed map[string]int `json:"placed"`
	Labs   map[string]int `json:"labs"`
	// LabPacks totals each science pack held by powered labs.
	LabPacks   map[string]int          `json:"lab_packs"`
	Assemblers luaList[assemblerProbe] `json:"assemblers"`
	Platforms  luaList[platform]       `json:"platforms"`
}

type assemblerProbe struct {
	Recipe           string `json:"recipe"`
	Status           string `json:"status"`
	ProductsFinished int    `json:"products_finished"`
	Output           int    `json:"output"`
}

// availableTech is a technology whose prerequisites are researched. Trigger
// technologies unlock by doing (craft, mine, build), not by lab research.
type availableTech struct {
	Name        string          `json:"name"`
	Trigger     string          `json:"trigger,omitempty"`
	Item        string          `json:"item,omitempty"`
	Count       int             `json:"count,omitempty"`
	Units       int             `json:"units,omitempty"`
	Ingredients luaList[string] `json:"ingredients,omitempty"`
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

const decisionPrompt = `You are the standing engineering project manager for one fair Factorio Space Age campaign. Pursue the solar system edge and verified engine victory. The game body performs work through scripted jobs; your decision only starts one job or requests one implementation gap. Never propose cheats, teleport, console mutation, a new world, or moving another game's processes. Choose the first concrete unmet prerequisite based on this observation. victory_probe.placed counts buildings already placed (do not rebuild what exists; inventory does not show placed items), victory_probe.labs counts labs by status. victory_probe.available lists technologies whose prerequisites are done: one with a trigger (e.g. craft-item lab x1) is unlocked by doing that with a build action; one with units needs a powered lab with those science packs. Research selection is automatic in game (the research autopilot queues the next goal-path technology whenever none is running), so never wait for or ask anyone to pick research; your job is to make it progress: power the labs, keep them stocked with science packs (build the packs, then the research intent carries them), and unlock trigger technologies. If the available job API cannot do it, select a gap for a supervised coding worker. Do not repeat an action whose target is already met. The observation's local_work lists existing local code and prior work; prefer gaps that reuse it. When bootstrap_blocked is true the runner still owns the game: only hold or delegate are allowed, so diagnose the runner's blocker from campaign, plan and body telemetry and delegate the matching gap (navigation for a body that cannot move or reach resources). A gap listed in reviewed_gaps is already integrated and only awaits deployment: hold instead of delegating it again. Return exactly one JSON object with keys intent, item, count, gap, reason. intent is hold, build, research, or delegate. build means existing Crew job_build for one real unlocked recipe; count is 1..100 and means an additional quantity for smelting, a pocket target for hand crafting, or a placement quantity for buildable entities. research means feed the existing queue only. delegate gap is one of power, research_queue, automation, space_travel, victory_evidence, navigation. hold means wait or report a blocker. Keep reason short and concrete. JSON only.`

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
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		detail := strings.TrimSpace(stderr.String() + " " + string(out))
		return decision{}, fmt.Errorf("Claude decision: %w: %s", err, clip(detail, 300))
	}
	var d decision
	if err := decodeDecision(out, &d); err != nil {
		return decision{}, err
	}
	d.Reason = clip(d.Reason, 300)
	return d, nil
}

// stripFences removes one surrounding Markdown code fence, which models add
// despite being asked for bare JSON.
func stripFences(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```")
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		s = s[nl+1:]
	}
	s = strings.TrimSpace(s)
	return strings.TrimSpace(strings.TrimSuffix(s, "```"))
}

func decodeDecision(raw []byte, out *decision) error {
	trimmed := stripFences(strings.TrimSpace(string(raw)))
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
