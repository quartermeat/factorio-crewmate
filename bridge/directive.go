package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// A directive is a goal written down: what to build, where it has to go, what it
// costs, and the steps to get there. The mod cannot read files -- Factorio gives
// runtime scripts no way to -- so directives live out here and arrive at the game
// already resolved into absolute positions and numbers.
type Directive struct {
	Name        string               `json:"name"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Anchor      Anchor               `json:"anchor"`
	Blueprint   string               `json:"blueprint"`
	Align       string               `json:"align"`
	Parameters  map[string]Parameter `json:"parameters"`
	Supplies    []json.RawMessage    `json:"supplies"`
	// Recipes that must be unlocked for this to be possible at all. The game
	// decides whether they are; this is just the list to ask about.
	Requires []string         `json:"requires_recipes"`
	Steps    []map[string]any `json:"steps"`
}

type Anchor struct {
	Find     string `json:"find"`     // "pump_spot", or "" to use Near directly
	Near     string `json:"near"`     // "player" or "body"
	Radius   int    `json:"radius"`   //
	Describe string `json:"describe"` // what the spot is, for explaining a failure
}

// A parameter is usually a number, but "which ore" is a parameter too, so any
// JSON scalar will do.
type Parameter struct {
	Default     any    `json:"default"`
	Description string `json:"description"`
}

type Spot struct {
	Position  Point `json:"position"`
	Direction int   `json:"direction"`
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func LoadDirectives(directory string) (map[string]*Directive, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("no directives at %s: %w", directory, err)
	}
	loaded := map[string]*Directive{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		contents, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return nil, err
		}
		var directive Directive
		if err := json.Unmarshal(contents, &directive); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if err := directive.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		loaded[directive.Name] = &directive
	}
	return loaded, nil
}

func (d *Directive) validate() error {
	if d.Name == "" {
		return fmt.Errorf("a directive needs a name")
	}
	if len(d.Steps) == 0 {
		return fmt.Errorf("%s has no steps", d.Name)
	}
	for index, step := range d.Steps {
		verb, _ := step["do"].(string)
		switch verb {
		case "say", "goto", "stamp", "build_ghosts", "insert", "take", "place", "repair", "creep", "connect", "wait",
			"fuel_all", "fuel_watch", "refuel_grid", "set_recipe", "find_power", "find_machine", "pickup_belt", "loot_corpse", "check_steam", "check_production", "check_products", "fluid_link", "item_link",
			"find_resource", "find_site", "drill_row", "belt_line", "belt_link", "pole_line", "check_power", "mine",
			"label", "jump", "include", "make", "craft", "survey", "explore", "resume_stage", "checkpoint",
			"shared_chest_place", "stash", "fetch", "power_link", "salvage",
			"lab_expand_prepare", "lab_expand_mark", "lab_expand_verify",
			"coal_feed_scan", "coal_feed_verify",
			"upkeep_scan", "upkeep_fuel", "upkeep_collect", "upkeep_repair", "upkeep_finish":
		case "":
			return fmt.Errorf("step %d has no \"do\"", index+1)
		default:
			return fmt.Errorf("step %d: nothing knows how to %q", index+1, verb)
		}
		if verb == "stamp" && d.Blueprint == "" {
			return fmt.Errorf("step %d stamps a blueprint but the directive has none", index+1)
		}
	}
	return nil
}

// Values may be written as "$parameter" anywhere a number belongs.
func (d *Directive) resolve(value any, parameters map[string]any) any {
	switch typed := value.(type) {
	case string:
		if name, found := strings.CutPrefix(typed, "$"); found {
			if resolved, known := parameters[name]; known {
				return resolved
			}
		}
		return typed
	case map[string]any:
		// Copy: nested maps are shared by every include of the same directive.
		copied := make(map[string]any, len(typed))
		for key, nested := range typed {
			copied[key] = d.resolve(nested, parameters)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, nested := range typed {
			copied[index] = d.resolve(nested, parameters)
		}
		return copied
	default:
		return value
	}
}

// Rewrite "$inner" to "$outer" so the including directive's parameters win.
func (d *Directive) rename(value any, aliases map[string]string) any {
	if len(aliases) == 0 {
		return value
	}
	switch typed := value.(type) {
	case string:
		if name, found := strings.CutPrefix(typed, "$"); found {
			if alias, aliased := aliases[name]; aliased {
				return alias
			}
		}
		return typed
	case map[string]any:
		// Copy: nested maps are shared by every include of the same directive.
		copied := make(map[string]any, len(typed))
		for key, nested := range typed {
			copied[key] = d.rename(nested, aliases)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, nested := range typed {
			copied[index] = d.rename(nested, aliases)
		}
		return copied
	default:
		return value
	}
}

func (d *Directive) settings(overrides map[string]any) map[string]any {
	values := map[string]any{}
	for name, parameter := range d.Parameters {
		values[name] = parameter.Default
	}
	for name, value := range overrides {
		values[name] = value
	}
	return values
}

// A directive can be built out of other directives: `include` pulls another
// one's steps in where it stands, which is how small reliable jobs add up to
// bigger ones without any of them needing to know about the others.
func (d *Directive) expand(all map[string]*Directive, depth int) ([]map[string]any, error) {
	if depth > 4 {
		return nil, fmt.Errorf("%s: directives are included too deeply", d.Name)
	}
	expanded := make([]map[string]any, 0, len(d.Steps))
	for _, step := range d.Steps {
		verb, _ := step["do"].(string)
		if verb != "include" {
			copied := map[string]any{}
			for key, value := range step {
				copied[key] = value
			}
			if (verb == "stamp" || verb == "find_site") && copied["blueprint"] == nil && d.Blueprint != "" {
				copied["blueprint"] = d.Blueprint
			}
			if (verb == "stamp" || verb == "find_site") && copied["align"] == nil && d.Align != "" {
				copied["align"] = d.Align
			}
			expanded = append(expanded, copied)
			continue
		}
		name, _ := step["directive"].(string)
		included, found := all[name]
		if !found {
			return nil, fmt.Errorf("%s includes %q, which does not exist", d.Name, name)
		}
		inner, err := included.expand(all, depth+1)
		if err != nil {
			return nil, err
		}
		// Defaults of the included directive, then any values given here. A value
		// written as "$something" is an alias: it keeps pointing at the including
		// directive's parameter, so a job can pass its own numbers down.
		values := included.settings(nil)
		aliases := map[string]string{}
		if overrides, given := step["parameters"].(map[string]any); given {
			for key, value := range overrides {
				if text, isText := value.(string); isText && strings.HasPrefix(text, "$") {
					aliases[key] = text
					continue
				}
				values[key] = value
			}
		}
		// An aliased parameter must not also be filled in from the included
		// directive's own defaults, or the alias never survives to be resolved.
		for key := range aliases {
			delete(values, key)
		}
		for _, innerStep := range inner {
			copied := map[string]any{}
			for key, value := range innerStep {
				copied[key] = included.rename(value, aliases)
			}
			for key, value := range copied {
				copied[key] = included.resolve(value, values)
			}
			// A condition on the include guards everything it brought in.
			if condition, carried := step["when"]; carried && copied["when"] == nil {
				copied["when"] = condition
			}
			// So does optionality: a job included as a nice-to-have -- a second
			// furnace built while the first one burns -- must be able to give up
			// without taking the directive that included it down too.
			if optional, carried := step["optional"]; carried && copied["optional"] == nil {
				copied["optional"] = optional
			}
			expanded = append(expanded, copied)
		}
	}
	return expanded, nil
}

// Compile turns the directive into the payload run_plan expects: steps with real
// coordinates, the blueprint attached to the step that stamps it, and the
// supplies the body must already be carrying.
func (d *Directive) Compile(anchor Spot, overrides map[string]any) (map[string]any, error) {
	return d.CompileWith(anchor, overrides, map[string]*Directive{d.Name: d})
}

func (d *Directive) CompileWith(anchor Spot, overrides map[string]any, all map[string]*Directive) (map[string]any, error) {
	parameters := d.settings(overrides)

	source, err := d.expand(all, 0)
	if err != nil {
		return nil, err
	}

	steps := make([]map[string]any, 0, len(source))
	for _, original := range source {
		step := map[string]any{}
		for key, value := range original {
			step[key] = value
		}
		if step["at"] == "anchor" {
			delete(step, "at")
			step["x"], step["y"] = anchor.Position.X, anchor.Position.Y
			step["direction"] = directionName(anchor.Direction)
		}
		if verb, _ := step["do"].(string); verb == "stamp" {
			if step["blueprint"] == nil {
				step["blueprint"] = d.Blueprint
			}
			if step["entity"] == nil {
				if align, ok := step["align"].(string); ok && align != "" {
					step["entity"] = align
				} else if d.Align != "" {
					step["entity"] = d.Align
				}
			}
		} else if verb == "find_site" && d.Blueprint != "" {
			// A site is only a site if the whole blueprint fits around the anchor.
			// find_site used to judge the pump alone and pick shores where a pole
			// beside it landed in the water; the stamp step then failed on a spot
			// find_site had just approved.
			if step["blueprint"] == nil {
				step["blueprint"] = d.Blueprint
			}
			if d.Align != "" && step["align"] == nil {
				step["align"] = d.Align
			}
		}
		for key, value := range step {
			step[key] = d.resolve(value, parameters)
		}
		steps = append(steps, step)
	}

	supplies := []map[string]any{}
	for _, raw := range d.Supplies {
		var supply map[string]any
		if err := json.Unmarshal(raw, &supply); err != nil {
			return nil, err
		}
		for key, value := range supply {
			supply[key] = d.resolve(value, parameters)
		}
		supplies = append(supplies, supply)
	}

	return map[string]any{
		"name":     d.Name,
		"steps":    steps,
		"requires": supplies,
	}, nil
}

var directionNames = map[int]string{0: "north", 4: "east", 8: "south", 12: "west"}

func directionName(direction int) string {
	if name, known := directionNames[direction]; known {
		return name
	}
	return "north"
}

// FindAnchor asks the game where this directive could actually happen.
func (d *Directive) FindAnchor(game *Game, at *Point) (Spot, error) {
	if at != nil {
		return Spot{Position: *at}, nil
	}
	switch d.Anchor.Find {
	case "pump_spot":
		radius := d.Anchor.Radius
		if radius == 0 {
			radius = 64
		}
		// Ask for a shore where the whole blueprint fits, not just the pump.
		request := map[string]any{"radius": radius, "limit": 1}
		if d.Blueprint != "" {
			request["blueprint"], request["align"] = d.Blueprint, d.Align
		}
		raw, err := game.Call("pump_spots", request)
		if err != nil {
			return Spot{}, err
		}
		var found struct {
			Spots []Spot `json:"spots"`
		}
		if err := json.Unmarshal(raw, &found); err != nil {
			return Spot{}, err
		}
		if len(found.Spots) == 0 {
			describe := d.Anchor.Describe
			if describe == "" {
				describe = "a suitable spot"
			}
			return Spot{}, fmt.Errorf("I cannot find %s within %d tiles", describe, radius)
		}
		return found.Spots[0], nil
	case "":
		raw, err := game.Call("status", nil)
		if err != nil {
			return Spot{}, err
		}
		var status struct {
			Body struct {
				Position Point `json:"position"`
			} `json:"body"`
		}
		if err := json.Unmarshal(raw, &status); err != nil {
			return Spot{}, err
		}
		return Spot{Position: status.Body.Position}, nil
	default:
		return Spot{}, fmt.Errorf("no way to find %q", d.Anchor.Find)
	}
}

func (d *Directive) Summary() string {
	parameters := make([]string, 0, len(d.Parameters))
	for name, parameter := range d.Parameters {
		parameters = append(parameters, fmt.Sprintf("%v=%v", name, parameter.Default))
	}
	sort.Strings(parameters)
	line := fmt.Sprintf("%-16s %s", d.Name, d.Title)
	if len(parameters) > 0 {
		line += " (" + strings.Join(parameters, ", ") + ")"
	}
	return line
}
