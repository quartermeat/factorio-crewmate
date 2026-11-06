package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The only thing a model is allowed to cause. Its output is parsed as data into
// this shape, validated against an allowlist, and turned into one of the same
// calls a typed /crew command makes. Free-form text from a model reaches the
// game only through `say`; nothing from a model ever reaches exec or a
// directive's parameters except the validated item and count below.
type Decision struct {
	Intent string // none, come, research, build, stop
	Item   string // build only: a real recipe name
	Count  int    // build only: clamped to 1..maxBuildCount
	Reply  string // short text for chat, already cleaned
}

const (
	maxBuildCount = 100
	maxReply      = 300
)

var allowedIntents = map[string]bool{"none": true, "come": true, "research": true, "build": true, "stop": true}

// What people call things, against what the game calls them.
var itemAliases = map[string]string{
	"furnace": "stone-furnace", "smelter": "stone-furnace",
	"chest": "wooden-chest", "box": "wooden-chest",
	"belt": "transport-belt", "drill": "burner-mining-drill",
	"burner-drill": "burner-mining-drill", "axe": "iron-axe",
	"pole": "small-electric-pole", "assembler": "assembling-machine-1",
}

// The recipe names that exist in this game, and which of them are still locked.
type RecipeBook struct {
	Names  map[string]bool
	Locked map[string]bool
}

func NewRecipeBook(names, locked []string) *RecipeBook {
	book := &RecipeBook{Names: map[string]bool{}, Locked: map[string]bool{}}
	for _, name := range names {
		book.Names[name] = true
	}
	for _, name := range locked {
		book.Locked[name] = true
	}
	return book
}

// Unlocked recipe names in a stable order, for the prompt.
func (b *RecipeBook) Available() []string {
	var names []string
	for name := range b.Names {
		if !b.Locked[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

var spaces = regexp.MustCompile(`\s+`)
var itemShape = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Resolve what a player or model called an item to a real recipe name, or say
// why it cannot be. Nothing outside the book gets through.
func (b *RecipeBook) Resolve(raw string) (string, error) {
	name := spaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	if !itemShape.MatchString(name) {
		return "", fmt.Errorf("%q is not an item name", truncate(raw, 40))
	}
	candidates := []string{name}
	if alias, found := itemAliases[name]; found {
		candidates = append([]string{alias}, candidates...)
	}
	if strings.HasSuffix(name, "s") {
		singular := strings.TrimSuffix(name, "s")
		if alias, found := itemAliases[singular]; found {
			candidates = append(candidates, alias)
		}
		candidates = append(candidates, singular)
	}
	for _, candidate := range candidates {
		if b.Names[candidate] {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("I do not know an item called %s", name)
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func clampCount(count int) int {
	if count < 1 {
		return 1
	}
	if count > maxBuildCount {
		return maxBuildCount
	}
	return count
}

// ParseDecision reads a model's answer. It must be one JSON object with exactly
// the contract's fields and values; anything else is rejected, not repaired. The
// only tolerated wrapping is a reasoning block or a single code fence, which
// brains put around JSON routinely and which carry no instruction.
func ParseDecision(raw string, book *RecipeBook) (Decision, error) {
	text := thinkBlock.ReplaceAllString(raw, "")
	text = orphanThink.ReplaceAllString(text, "")
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(text, "```")
		text = strings.TrimPrefix(text, "json")
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "```"))
	}
	if text == "" {
		return Decision{}, errors.New("empty answer")
	}

	var fields struct {
		Intent *string `json:"intent"`
		Item   any     `json:"item"`
		Count  any     `json:"count"`
		Reply  any     `json:"reply"`
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fields); err != nil {
		return Decision{}, fmt.Errorf("not the JSON contract: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Decision{}, errors.New("anything after the JSON object is not allowed")
	}
	if fields.Intent == nil {
		return Decision{}, errors.New("no intent")
	}
	intent := strings.ToLower(strings.TrimSpace(*fields.Intent))
	if !allowedIntents[intent] {
		return Decision{}, fmt.Errorf("intent %q is not allowed", truncate(*fields.Intent, 30))
	}

	decision := Decision{Intent: intent}
	switch reply := fields.Reply.(type) {
	case nil:
	case string:
		decision.Reply = cleanChatReply(reply)
	default:
		return Decision{}, errors.New("reply must be a string")
	}

	if intent != "build" {
		if !emptyField(fields.Item) || !emptyField(fields.Count) {
			return Decision{}, fmt.Errorf("item and count belong only to build, not %s", intent)
		}
		return decision, nil
	}

	name, isText := fields.Item.(string)
	if !isText || strings.TrimSpace(name) == "" {
		return Decision{}, errors.New("build needs an item")
	}
	resolved, err := book.Resolve(name)
	if err != nil {
		return Decision{}, err
	}
	decision.Item = resolved
	decision.Count = 1
	switch count := fields.Count.(type) {
	case nil:
	case float64:
		if math.IsNaN(count) || math.IsInf(count, 0) {
			return Decision{}, errors.New("count is not a number")
		}
		decision.Count = clampCount(int(math.Max(-1e6, math.Min(1e6, count))))
	default:
		return Decision{}, errors.New("count must be a number")
	}
	return decision, nil
}

func emptyField(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	}
	return false
}

// A request typed as plain chat that starts with "crew": work even when no model
// is reachable. Only the verbs research, build, stop and come exist here. The
// boolean says whether the line was addressed to Crew with a known verb; an
// error then means it was but could not be carried out as written.
var directLine = regexp.MustCompile(`(?i)^\s*crew\b[\s,:;.!-]*(research|build|stop|come|summon)\b[\s,:;.!-]*(.*?)[\s.!?]*$`)

func ParseDirect(message string, book *RecipeBook) (Decision, bool, error) {
	match := directLine.FindStringSubmatch(message)
	if match == nil {
		return Decision{}, false, nil
	}
	verb, rest := strings.ToLower(match[1]), strings.TrimSpace(match[2])
	switch verb {
	case "research":
		return Decision{Intent: "research"}, true, nil
	case "stop":
		return Decision{Intent: "stop"}, true, nil
	case "come", "summon":
		return Decision{Intent: "come"}, true, nil
	}

	// build <item> [count]  or  build <count> <item>
	words := strings.Fields(rest)
	count := 1
	if len(words) > 1 {
		if n, err := strconv.Atoi(words[len(words)-1]); err == nil {
			count, words = n, words[:len(words)-1]
		} else if n, err := strconv.Atoi(words[0]); err == nil {
			count, words = n, words[1:]
		}
	}
	if len(words) == 0 {
		return Decision{}, true, errors.New("build what? Try: crew build stone-furnace 2")
	}
	item, err := book.Resolve(strings.Join(words, " "))
	if err != nil {
		return Decision{}, true, err
	}
	return Decision{Intent: "build", Item: item, Count: clampCount(count)}, true, nil
}
