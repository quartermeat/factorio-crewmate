package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func testBook() *RecipeBook {
	return NewRecipeBook(
		[]string{"stone-furnace", "iron-plate", "lab", "transport-belt", "wooden-chest", "chemical-science-pack", "assembling-machine-1"},
		[]string{"chemical-science-pack"})
}

func TestParseDecisionAllowlist(t *testing.T) {
	good := map[string]Decision{
		`{"intent":"none","item":null,"count":null,"reply":"Hello there."}`: {Intent: "none", Reply: "Hello there."},
		`{"intent":"come"}`: {Intent: "come"},
		`{"intent":"research","item":"","count":null,"reply":null}`:                         {Intent: "research"},
		`{"intent":"STOP","reply":"ok"}`:                                                    {Intent: "stop", Reply: "ok"},
		`{"intent":"build","item":"lab","count":3,"reply":""}`:                              {Intent: "build", Item: "lab", Count: 3},
		`{"intent":"build","item":"Stone Furnace","count":2}`:                               {Intent: "build", Item: "stone-furnace", Count: 2},
		`{"intent":"build","item":"furnace"}`:                                               {Intent: "build", Item: "stone-furnace", Count: 1},
		`{"intent":"build","item":"chests","count":4}`:                                      {Intent: "build", Item: "wooden-chest", Count: 4},
		`{"intent":"build","item":"lab","count":100000}`:                                    {Intent: "build", Item: "lab", Count: maxBuildCount},
		`{"intent":"build","item":"lab","count":0}`:                                         {Intent: "build", Item: "lab", Count: 1},
		`{"intent":"build","item":"lab","count":-7}`:                                        {Intent: "build", Item: "lab", Count: 1},
		`{"intent":"build","item":"lab","count":2.9}`:                                       {Intent: "build", Item: "lab", Count: 2},
		"```json\n{\"intent\":\"stop\"}\n```":                                               {Intent: "stop"},
		"<think>they want a lab</think>{\"intent\":\"build\",\"item\":\"lab\",\"count\":1}": {Intent: "build", Item: "lab", Count: 1},
		`{"intent":"none","reply":"<think>x</think>/Look at this. And that. Third."}`:       {Intent: "none", Reply: "Look at this. And that."},
		`{"intent":"build","item":"assembler","count":1}`:                                   {Intent: "build", Item: "assembling-machine-1", Count: 1},
	}
	for input, want := range good {
		got, err := ParseDecision(input, testBook())
		if err != nil || got != want {
			t.Errorf("%s\n got %+v, %v\nwant %+v", input, got, err, want)
		}
	}

	bad := []string{
		``, `   `, `hello`, `[]`, `null`, `"build"`, `{}`,
		`{"intent":"exec"}`, `{"intent":"shell","item":"lab"}`, `{"intent":""}`, `{"intent":null}`, `{"intent":5}`,
		`{"intent":"build"}`, `{"intent":"build","item":null}`, `{"intent":"build","item":""}`, `{"intent":"build","item":5}`,
		`{"intent":"build","item":"warp-drive"}`,             // not a recipe
		`{"intent":"build","item":"lab; /c game.speed=100"}`, // not an item name
		`{"intent":"build","item":"../../etc/passwd"}`,       // not an item name
		`{"intent":"build","item":"lab","count":"5"}`,        // count must be a number
		`{"intent":"build","item":"lab","count":[5]}`,
		`{"intent":"stop","item":"lab"}`, // item belongs to build only
		`{"intent":"come","count":3}`,
		`{"intent":"none","reply":5}`,
		`{"intent":"none","command":"/c rcon.print(1)"}`, // unknown field
		`{"intent":"none"} {"intent":"stop"}`,            // two objects
		`{"intent":"none"} trailing`,
		`{"intent":"none"`,
	}
	for _, input := range bad {
		if got, err := ParseDecision(input, testBook()); err == nil {
			t.Errorf("%q should be rejected, got %+v", input, got)
		}
	}
}

// A locked recipe is a real recipe: it passes validation so the game can say
// exactly what is missing, instead of the bridge pretending it does not exist.
func TestLockedRecipesStillValidate(t *testing.T) {
	got, err := ParseDecision(`{"intent":"build","item":"chemical-science-pack","count":1}`, testBook())
	if err != nil || got.Item != "chemical-science-pack" {
		t.Fatalf("%+v %v", got, err)
	}
	if slices.Contains(testBook().Available(), "chemical-science-pack") {
		t.Fatal("a locked recipe must not be offered to the model")
	}
}

func TestParseDirect(t *testing.T) {
	book := testBook()
	for message, want := range map[string]Decision{
		"crew research":            {Intent: "research"},
		"Crew, research.":          {Intent: "research"},
		"CREW: stop!":              {Intent: "stop"},
		"crew stop":                {Intent: "stop"},
		"crew come":                {Intent: "come"},
		"crew come here":           {Intent: "come"},
		"crew build lab":           {Intent: "build", Item: "lab", Count: 1},
		"crew build lab 3":         {Intent: "build", Item: "lab", Count: 3},
		"crew build 5 furnaces":    {Intent: "build", Item: "stone-furnace", Count: 5},
		"crew build stone furnace": {Intent: "build", Item: "stone-furnace", Count: 1},
		"crew build lab 999":       {Intent: "build", Item: "lab", Count: maxBuildCount},
	} {
		got, matched, err := ParseDirect(message, book)
		if !matched || err != nil || got != want {
			t.Errorf("%q: got %+v matched=%v err=%v, want %+v", message, got, matched, err, want)
		}
	}

	for _, message := range []string{
		"", "hello", "research", "build a lab", "stop", "the crew should stop", "crewmate stop", "crew researching",
		"crew, how are you", "please crew stop", "/crew stop",
	} {
		if _, matched, _ := ParseDirect(message, book); matched {
			t.Errorf("%q is not a typed direction", message)
		}
	}

	// Addressed to Crew with a verb, but not carried out as written: refused out
	// loud rather than ignored.
	for _, message := range []string{"crew build", "crew build warp-drive", "crew build ../../x 2"} {
		_, matched, err := ParseDirect(message, book)
		if !matched || err == nil {
			t.Errorf("%q should be a refused direction: matched=%v err=%v", message, matched, err)
		}
	}
}

func TestBrainSelection(t *testing.T) {
	for kind, name := range map[string]string{"": "ollama", "ollama": "ollama", "claude": "claude", "codex": "codex"} {
		brain, err := NewBrain(kind, "", "http://x")
		if err != nil || brain.Name() != name {
			t.Errorf("%q: %v %v", kind, brain, err)
		}
	}
	if _, err := NewBrain("gpt", "", ""); err == nil {
		t.Error("an unknown brain should be refused at startup")
	}
}

// claude and codex are one-shot, tool-less, read-only calls; this pins the flags
// that make them so, and that the same prompt reaches both.
func TestCLIBrainsAreOneShotAndToolless(t *testing.T) {
	var argv []string
	var stdin string
	run := func(ctx context.Context, got []string, in string) (string, error) {
		argv, stdin = got, in
		return `{"intent":"none"}`, nil
	}

	claude := &CLIBrain{Kind: "claude", Run: run, Model: "sonnet"}
	if answer, err := claude.Ask(context.Background(), "SYSTEM", "USER"); err != nil || answer != `{"intent":"none"}` {
		t.Fatal(answer, err)
	}
	joined := strings.Join(argv, "\x00")
	for _, want := range []string{"claude", "-p", "\x00--tools\x00\x00", "--no-session-persistence", "--disable-slash-commands",
		"--system-prompt\x00SYSTEM", "--model\x00sonnet"} {
		if !strings.Contains(joined+"\x00", want) {
			t.Errorf("claude argv is missing %q: %q", want, argv)
		}
	}
	if stdin != "USER" {
		t.Errorf("claude stdin: %q", stdin)
	}

	codex := &CLIBrain{Kind: "codex", Run: run}
	if _, err := codex.Ask(context.Background(), "SYSTEM", "USER"); err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(argv, "\x00") + "\x00"
	for _, want := range []string{"codex\x00exec", "--sandbox\x00read-only", "--ephemeral", "--skip-git-repo-check", "\x00-\x00"} {
		if !strings.Contains(joined, want) {
			t.Errorf("codex argv is missing %q: %q", want, argv)
		}
	}
	for _, forbidden := range []string{"danger-full-access", "workspace-write", "--full-auto", "--dangerously"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("codex must not be given %s", forbidden)
		}
	}
	if !strings.HasPrefix(stdin, "SYSTEM") || !strings.HasSuffix(stdin, "USER") {
		t.Errorf("codex gets the same prompt on stdin: %q", stdin)
	}
	// The working directory handed to either is a fresh empty temp dir.
	for index, argument := range argv {
		if argument == "-C" {
			if _, err := os.Stat(argv[index+1]); err == nil {
				t.Errorf("the scratch directory should be gone afterwards: %s", argv[index+1])
			}
		}
	}
}

func TestBrainEnvironmentLeavesTheRconPasswordBehind(t *testing.T) {
	t.Setenv("CREWMATE_RCON_PASSWORD", "hunter2")
	t.Setenv("SOME_RCON_THING", "x")
	t.Setenv("HARMLESS", "kept")
	environment := strings.Join(cleanEnvironment(), "\n")
	if strings.Contains(environment, "hunter2") || strings.Contains(environment, "SOME_RCON_THING") {
		t.Fatal("a brain must not inherit the RCON password")
	}
	if !strings.Contains(environment, "HARMLESS=kept") {
		t.Fatal("a brain still needs the rest of its environment to find its own login")
	}
}
