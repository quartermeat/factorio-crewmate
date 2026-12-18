package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
)

// A minimal MCP server over stdio: initialize, tools/list, tools/call. Nothing
// here needs a framework, and a dependency-free binary is easier to trust with a
// socket into a live game.
const protocolVersion = "2024-11-05"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Call        string         `json:"-"`
	// Tools that are more than one call into the game carry their own handler.
	Handler func(*Game, map[string]any) (string, error) `json:"-"`
}

func object(properties map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func number(description string) map[string]any {
	return map[string]any{"type": "number", "description": description}
}

func text(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func tools() []Tool {
	return []Tool{
		{
			Name:        "factory_status",
			Description: "Overall state of the game: where the crewmate's body is and what it is doing, connected players, current research, pollution, what the factory produced and consumed in the last minute, machines currently stalled, and any space platforms.",
			InputSchema: object(map[string]any{}),
			Call:        "status",
		},
		{
			Name:        "crew_look",
			Description: "What is around the crewmate right now: entity counts, the nearest notable entities with their status, and ore patches within the radius.",
			InputSchema: object(map[string]any{"radius": number("tiles to look out to, default 32, max 128")}),
			Call:        "look",
		},
		{
			Name:        "crew_hear",
			Description: "Chat said in game since the last call. Drains what it returns.",
			InputSchema: object(map[string]any{}),
			Call:        "hear",
		},
		{
			Name:        "crew_say",
			Description: "Say something in the game's chat, tagged as the crewmate.",
			InputSchema: object(map[string]any{"message": text("what to say")}, "message"),
			Call:        "say",
		},
		{
			Name:        "crew_spawn",
			Description: "Put a body in the world, next to a connected player by default. No personality is needed; a primary (and optionally a different secondary) may be named as a voice and is validated together. Replaces any existing body.",
			InputSchema: object(map[string]any{
				"primary":   text("optional primary personality name; flavour and voice only"),
				"secondary": text("optional different secondary personality name"),
				"player":    text("player name to spawn beside"),
				"surface":   text("surface name, default nauvis"),
			}),
			Call: "spawn",
		},
		{
			Name: "crew_build",
			Description: "Direct the crewmate to build something: it works out the recipe tree, uses what it carries, hand-mines raw inputs, " +
				"smelts what needs smelting, crafts the rest and places the result next to the player. Never takes from chests. " +
				"Refuses up front, saying exactly what is missing, if an input cannot be had by hand or the recipe is locked. " +
				"Returns immediately; the crewmate reports progress in game chat. Same call as chat or /crew build.",
			InputSchema: object(map[string]any{
				"item":   text("recipe name, e.g. stone-furnace"),
				"count":  number("how many, default 1"),
				"player": text("player name to place the result beside"),
			}, "item"),
			Call: "job_build",
		},
		{
			Name: "crew_research",
			Description: "Direct the crewmate to feed the research the player already queued: it makes the science packs still needed from raw materials " +
				"and carries them to the labs. It never adds to or reorders the queue; with nothing queued or no lab it says so and waits.",
			InputSchema: object(map[string]any{"player": text("player who asked")}),
			Call:        "job_research",
		},
		{
			Name:        "research_state",
			Description: "Read the force's current research, queue and progress, sorted researched technologies, and technologies researchable now with science cost and ingredients. Also reports validated campaign queue actions. Use it to choose one eligible technology and verify actual completion.",
			InputSchema: object(map[string]any{}),
			Call:        "research_state",
		},
		{
			Name:        "queue_research",
			Description: "Explicitly add exactly one named technology to the force research queue after checking it exists, is enabled, is unfinished, has researched prerequisites, and uses lab science rather than a trigger. Returns a clear game-side refusal otherwise. Does not start Crew's science delivery job.",
			InputSchema: object(map[string]any{"tech": text("technology prototype name from research_state")}, "tech"),
			Call:        "queue_research",
		},
		{
			Name:        "crew_stop",
			Description: "Interrupt whatever job or directive the crewmate is on. It stands still and waits for direction.",
			InputSchema: object(map[string]any{}),
			Call:        "job_stop",
		},
		{
			Name: "crew_auto",
			Description: "Whether the crewmate's personality may choose research and chores by itself. Off by default: it waits for direction. " +
				"Pass enabled to change it; omit to read it.",
			InputSchema: object(map[string]any{"enabled": map[string]any{"type": "boolean", "description": "true to let it act unprompted"}}),
			Call:        "auto",
		},
		{
			Name:        "crew_walk_to",
			Description: "Walk the body to a map position. It steers in a straight line and sidesteps obstacles; it is not a path finder.",
			InputSchema: object(map[string]any{"x": number("map x"), "y": number("map y")}, "x", "y"),
			Call:        "walk_to",
		},
		{
			Name:        "crew_follow",
			Description: "Follow a player around until told otherwise.",
			InputSchema: object(map[string]any{"player": text("player name, default the first player")}),
			Call:        "follow",
		},
		{
			Name:        "crew_halt",
			Description: "Stop walking and stand still.",
			InputSchema: object(map[string]any{}),
			Call:        "halt",
		},
		{
			Name: "directive_list",
			Description: "Standing directives the companion knows how to carry out: named jobs defined in files, " +
				"each with its own parameters. Nothing runs until one is started.",
			InputSchema: object(map[string]any{}),
			Handler:     listDirectives,
		},
		{
			Name: "directive_run",
			Description: "Set a directive going. The companion finds a site, marks the layout out as ghosts and builds it " +
				"from what it is carrying, without further instruction. Returns immediately; watch it with plan_status.",
			InputSchema: object(map[string]any{
				"name":       text("directive name, as listed by directive_list"),
				"parameters": map[string]any{"type": "object", "description": "overrides for the directive's parameters"},
			}, "name"),
			Handler: runDirective,
		},
		{
			Name:        "plan_status",
			Description: "How the current directive is going: which step, what it has built so far, and why it stopped if it did.",
			InputSchema: object(map[string]any{}),
			Call:        "plan_status",
		},
		{
			Name:        "plan_cancel",
			Description: "Stop the directive the companion is carrying out. Anything already built stays built.",
			InputSchema: object(map[string]any{}),
			Call:        "cancel_plan",
		},
		{
			Name:        "crew_carrying",
			Description: "What the companion has in its pockets, and how far it can reach. Directives fail when it is short of materials.",
			InputSchema: object(map[string]any{}),
			Call:        "carrying",
		},
		{
			Name: "shared_chest_place",
			Description: "Have Crew make and physically place one shared chest near its base or the supplied position. " +
				"Returns immediately; check plan_status for progress, then shared_chest_status for the designated chest.",
			InputSchema: object(map[string]any{"near": map[string]any{"type": "object", "description": "optional position with numeric x and y"}}),
			Call:        "shared_chest_place",
		},
		{
			Name: "crew_stash",
			Description: "Walk to the shared chest and deposit carried items. By default Crew keeps one fuel stack; " +
				"pass keep to choose exact item counts. Returns immediately; check plan_status and shared_chest_status.",
			InputSchema: object(map[string]any{"keep": map[string]any{"type": "array", "description": "items to retain, each with name and count", "items": map[string]any{"type": "object"}}}),
			Call:        "stash",
		},
		{
			Name: "crew_fetch",
			Description: "Walk to the shared chest and take up to count of an item into Crew's inventory. " +
				"Returns immediately; plan_status reports the amount actually taken.",
			InputSchema: object(map[string]any{"item": text("item prototype name"), "count": number("maximum to take")}, "item", "count"),
			Call:        "fetch",
		},
		{
			Name:        "shared_chest_status",
			Description: "Read the designated chest's surface, position, and contents array. Reports a destroyed or missing chest explicitly.",
			InputSchema: object(map[string]any{}),
			Call:        "shared_chest_status",
		},
		{
			Name:        "crew_screenshot",
			Description: "Render a screenshot from the body's position and return its file path. Requires a graphical client to be joined: a headless server cannot draw.",
			InputSchema: object(map[string]any{
				"overview": map[string]any{"type": "boolean", "description": "Fit the force’s production machines on the body’s surface"},
				"zoom":     number("zoom, default 0.6; lower sees more"),
				"width":    number("pixels, default 1280"),
				"height":   number("pixels, default 720"),
			}),
			Call: "screenshot",
		},
	}
}

type MCP struct {
	game *Game
	out  *json.Encoder
}

func ServeMCP(game *Game) error {
	server := &MCP{game: game, out: json.NewEncoder(os.Stdout)}
	reader := bufio.NewReaderSize(os.Stdin, 1<<20)
	decoder := json.NewDecoder(reader)
	for {
		var message request
		if err := decoder.Decode(&message); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		server.handle(message)
	}
}

func (m *MCP) reply(id json.RawMessage, result any) {
	m.out.Encode(response{JSONRPC: "2.0", ID: id, Result: result})
}

func (m *MCP) fail(id json.RawMessage, code int, message string) {
	m.out.Encode(response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
}

func (m *MCP) handle(message request) {
	switch message.Method {
	case "initialize":
		m.reply(message.ID, map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "crewmate", "version": version},
		})
	case "ping":
		m.reply(message.ID, map[string]any{})
	case "tools/list":
		list := []Tool{}
		list = append(list, tools()...)
		m.reply(message.ID, map[string]any{"tools": list})
	case "tools/call":
		m.callTool(message)
	default:
		if len(message.ID) > 0 {
			m.fail(message.ID, -32601, "unknown method: "+message.Method)
		}
	}
}

func (m *MCP) callTool(message request) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(message.Params, &params); err != nil {
		m.fail(message.ID, -32602, err.Error())
		return
	}
	for _, tool := range tools() {
		if tool.Name != params.Name {
			continue
		}
		var result string
		var err error
		if tool.Handler != nil {
			result, err = tool.Handler(m.game, params.Arguments)
		} else {
			var raw json.RawMessage
			raw, err = m.game.Call(tool.Call, params.Arguments)
			result = string(raw)
		}
		if err != nil {
			m.reply(message.ID, map[string]any{
				"content": []any{map[string]any{"type": "text", "text": err.Error()}},
				"isError": true,
			})
			return
		}
		m.reply(message.ID, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": result}},
		})
		return
	}
	m.fail(message.ID, -32602, fmt.Sprintf("unknown tool: %s", params.Name))
}

// Directives need the files as well as the game, so they run out here rather
// than as a single call into the mod.
func listDirectives(_ *Game, _ map[string]any) (string, error) {
	known, err := LoadDirectives(*directives)
	if err != nil {
		return "", err
	}
	listed := make([]map[string]any, 0, len(known))
	for _, directive := range known {
		parameters := map[string]any{}
		for name, parameter := range directive.Parameters {
			parameters[name] = parameter.Default
		}
		listed = append(listed, map[string]any{
			"name":        directive.Name,
			"title":       directive.Title,
			"description": directive.Description,
			"parameters":  parameters,
			"needs_site":  directive.Anchor.Describe,
		})
	}
	sort.Slice(listed, func(a, b int) bool {
		return listed[a]["name"].(string) < listed[b]["name"].(string)
	})
	encoded, err := json.Marshal(map[string]any{"directives": listed})
	return string(encoded), err
}

func runDirective(game *Game, arguments map[string]any) (string, error) {
	name, _ := arguments["name"].(string)
	known, err := LoadDirectives(*directives)
	if err != nil {
		return "", err
	}
	chosen, found := known[name]
	if !found {
		return "", fmt.Errorf("no directive called %q", name)
	}

	overrides := map[string]any{}
	if raw, given := arguments["parameters"].(map[string]any); given {
		for key, value := range raw {
			overrides[key] = value
		}
	}

	spot, err := chosen.FindAnchor(game, nil)
	if err != nil {
		return "", err
	}
	payload, err := chosen.CompileWith(spot, overrides, known)
	if err != nil {
		return "", err
	}
	started, err := game.Call("run_plan", payload)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(map[string]any{
		"started": json.RawMessage(started),
		"site":    spot,
	})
	return string(encoded), err
}
