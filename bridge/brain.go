package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// A brain is whatever reads the player's chat and answers with the strict JSON
// contract in decision.go. It is the only thing the chat loop knows about the
// model, so Claude, Codex or a local Ollama model can sit in the driver's seat
// without anything else changing: same prompt, same contract, same validation.
//
// A brain gets text and returns text. It is never handed a tool, a file or a
// shell, and nothing it returns is run: the bridge parses it as data, validates
// it against an allowlist, and acts through the same calls a typed command uses.
type Brain interface {
	Name() string
	Ask(ctx context.Context, system, user string) (string, error)
}

const brainTimeout = 60 * time.Second

// NewBrain builds the brain selected by `serve -brain`.
func NewBrain(kind, model, url string) (Brain, error) {
	switch kind {
	case "", "ollama":
		return &OllamaBrain{URL: url, Model: model}, nil
	case "claude":
		return &CLIBrain{Kind: "claude", Model: model}, nil
	case "codex":
		return &CLIBrain{Kind: "codex", Model: model}, nil
	}
	return nil, fmt.Errorf("unknown brain %q: use ollama, claude or codex", kind)
}

// OllamaBrain talks to a local Ollama server.
type OllamaBrain struct {
	URL, Model string
	Client     *http.Client
}

func (o *OllamaBrain) Name() string { return "ollama" }

func (o *OllamaBrain) Ask(ctx context.Context, system, user string) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"model": o.Model,
		"messages": []ollamaMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		"stream":     false,
		"format":     "json",
		"keep_alive": "10m",
	})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, brainTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.URL, "/")+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	client := o.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var result struct {
		Message ollamaMessage `json:"message"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	return result.Message.Content, nil
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CLIBrain runs `claude` or `codex` as a one-shot, non-interactive call. The
// prompt goes in on stdin and the answer comes back on stdout; nothing is asked
// of either tool except to produce text.
//
// What stops them doing more than that:
//   - claude: print mode, with the built-in tool set emptied (--tools ""), no
//     slash commands, no session saved, and MCP servers ignored.
//   - codex: `exec` in the read-only sandbox, ephemeral (no session saved), and
//     with no git or workspace to speak of.
//   - both: started in a fresh empty directory, so there is no file worth
//     reading even if a tool were available, with the parent's secrets left out
//     of the environment.
type CLIBrain struct {
	Kind  string // "claude" or "codex"
	Model string // optional --model override
	// Binary overrides the executable, for tests.
	Binary string
	// Run replaces the process for tests; it receives the argv and stdin.
	Run func(ctx context.Context, argv []string, stdin string) (string, error)
}

func (c *CLIBrain) Name() string { return c.Kind }

// Arguments builds the command line, kept separate so a test can pin down
// exactly which flags a brain is started with.
func (c *CLIBrain) Arguments(system, workdir string) []string {
	switch c.Kind {
	case "claude":
		arguments := []string{
			"-p",
			"--tools", "",
			"--disable-slash-commands",
			"--no-session-persistence",
			"--strict-mcp-config",
			"--output-format", "text",
			"--system-prompt", system,
		}
		if c.Model != "" {
			arguments = append(arguments, "--model", c.Model)
		}
		return arguments
	default: // codex: the system prompt travels at the head of stdin instead
		arguments := []string{
			"exec",
			"--sandbox", "read-only",
			"--skip-git-repo-check",
			"--ephemeral",
			"--color", "never",
			"-C", workdir,
		}
		if c.Model != "" {
			arguments = append(arguments, "--model", c.Model)
		}
		return append(arguments, "-")
	}
}

func (c *CLIBrain) Ask(ctx context.Context, system, user string) (string, error) {
	workdir, err := os.MkdirTemp("", "crewmate-brain-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workdir)

	arguments := c.Arguments(system, workdir)
	stdin := user
	if c.Kind == "codex" {
		stdin = system + "\n\n" + user
	}
	binary := c.Binary
	if binary == "" {
		binary = c.Kind
	}
	argv := append([]string{binary}, arguments...)

	ctx, cancel := context.WithTimeout(ctx, brainTimeout)
	defer cancel()
	if c.Run != nil {
		return c.Run(ctx, argv, stdin)
	}
	command := exec.CommandContext(ctx, argv[0], argv[1:]...)
	command.Dir = workdir
	command.Stdin = strings.NewReader(stdin)
	command.Env = cleanEnvironment()
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 200 {
			detail = detail[:200]
		}
		return "", fmt.Errorf("%s failed: %w %s", c.Kind, err, detail)
	}
	return stdout.String(), nil
}

// The brain keeps what it needs to find its own login and nothing else of ours:
// in particular not the RCON password.
func cleanEnvironment() []string {
	var kept []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.Contains(name, "RCON") || strings.HasPrefix(name, "CREWMATE_") {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}
