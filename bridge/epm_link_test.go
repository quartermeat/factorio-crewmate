package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEPMLinkReceipt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	thread := "12345678-1234-1234-1234-123456789abc"
	config := filepath.Join(home(), ".config/crewmate")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "epm-thread"), []byte(thread), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := loadLink()
	if err != nil {
		t.Fatal(err)
	}
	id, err := l.receive("quartermeat", "private question")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{id, "confirmed"}
	t.Setenv("CODEX_THREAD_ID", "other")
	if epmLinkedCLI("epm-reply", args) == nil {
		t.Fatal("accepted wrong thread")
	}
	t.Setenv("CODEX_THREAD_ID", thread)
	if err := epmLinkedCLI("epm-reply", args); err != nil {
		t.Fatal(err)
	}
	if epmLinkedCLI("epm-reply", args) == nil {
		t.Fatal("overwrote answer")
	}
	c := &scriptedConsole{replies: []string{"no", "yes"}}
	s := epmSession{game: &Game{client: c}, link: l}
	for i := 0; i < 3; i++ {
		if err := s.deliver(); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.commands) != 2 {
		t.Fatal("delivery count", len(c.commands))
	}
}

func TestEPMSlashRouting(t *testing.T) {
	for _, tc := range []struct {
		name, who, owner string
		commands         int
	}{
		{"owner", "quartermeat", "yes", 3}, {"unverified owner", "quartermeat", "no", 2}, {"other", "visitor", "yes", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feed := "{\"ok\":true,\"result\":{\"tick\":21,\"sequence\":2,\"heard\":[{\"seq\":2,\"tick\":21,\"direct\":true,\"who\":\"" + tc.who + "\",\"message\":\"exit game\"}]}}"
			c := &scriptedConsole{replies: []string{feed, tc.owner, "yes"}}
			s := epmSession{game: &Game{client: c}, ready: true, last: epmFeed{Tick: 20, Sequence: 1}, play: func(exit bool) (int, error) {
				if exit {
					t.Fatal("slash invoked exit shortcut")
				}
				return 0, nil
			}}
			if err := s.step(); err != nil {
				t.Fatal(err)
			}
			if len(c.commands) != tc.commands {
				t.Fatalf("got %d commands", len(c.commands))
			}
		})
	}
}

func TestIntegrationEPMCommand(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip()
	}
	g := hostTestWorld(t)
	raw, err := g.exec("/sc rcon.print(commands.commands.epm and 'registered' or 'missing')")
	if err != nil || raw != "registered" {
		t.Fatal("epm registration", raw, err)
	}
	if _, err := g.client.Exec("/epm RCON must be ignored"); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
	for _, feed := range []string{"epm_chat_after", "chat_after"} {
		raw, err := g.Call(feed, epmMap{"sequence": 0})
		if err != nil {
			t.Fatal(err)
		}
		var f epmFeed
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		for _, line := range f.Heard {
			if line.Direct || strings.Contains(line.Message, "RCON must be ignored") {
				t.Fatal("server command entered chat")
			}
		}
	}
}
