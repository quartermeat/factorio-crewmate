package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestEPMSmoke(t *testing.T) {
	if os.Getenv("EPM_SMOKE") != "1" {
		t.Skip()
	}
	answer, err := epmAnswer(`{"Chat":["What game is this? Can you use tools?"]}`)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(answer)
}

func TestEPMPrivate(t *testing.T) {
	c := &scriptedConsole{replies: []string{"yes", "no", "error"}}
	s := epmSession{game: &Game{client: c}}
	hostile := "' ); game.print('oops') --\n[color=red]🎮"
	if ok, err := s.private("", epmText(hostile), true); !ok || err != nil {
		t.Fatal(err)
	}
	cmd := c.commands[0]
	for _, want := range []string{"game.get_player(1)", "1816403792", "camera_status", "p.connected", "p.name==''", "#game.connected_players==1", "game.players"} {
		if !strings.Contains(cmd, want) {
			t.Fatal(want)
		}
	}
	if !regexp.MustCompile(`p\.print\('(?:\\[0-9]{3})+'\)`).MatchString(cmd) || strings.Contains(cmd, "game.print") || strings.Contains(epmText(hostile), "[") {
		t.Fatal(cmd)
	}
	if ok, err := s.private("quartermeat", "hello", false); ok || err != nil {
		t.Fatal(err)
	}
	if ok, err := s.private("", "hello", false); ok || err == nil {
		t.Fatal("unexpected guard accepted")
	}
}

func TestEPMExit(t *testing.T) {
	for _, msg := range []string{"EPM, exit game?", "EPM exit game now", "'EPM, exit game'", "/EPM exit game", "EPM, exit game;", "EPM exit game\nplease"} {
		if epmExit.MatchString(msg) {
			t.Fatal(msg)
		}
	}
	const line = `{"ok":true,"result":{"sequence":4,"tick":130,"heard":[{"seq":4,"tick":125,"who":"","message":"epm, EXIT game."}]}}`
	for _, test := range []struct {
		name, feed, owner string
		pid, after        int
		want              bool
	}{
		{"valid", line, "yes", 42, 42, true},
		{"named", strings.Replace(line, `"who":""`, `"who":"quartermeat"`, 1), "yes", 42, 42, true},
		{"ambiguous", line, "no", 42, 42, false},
		{"transition", line, "yes", -1, -1, false},
		{"unmanaged", line, "yes", 0, 0, false},
		{"new PID", line, "yes", 42, 43, false},
		{"stale", strings.Replace(line, "125", "12", 1), "yes", 42, 42, false},
		{"duplicate", strings.Replace(line, `"seq":4`, `"seq":3`, 1), "yes", 42, 42, false},
		{"agent", strings.Replace(line, `"who":""`, `"who":"Crew"`, 1), "yes", 42, 42, false},
		{"absent", strings.Replace(line, `"who":"",`, "", 1), "yes", 42, 42, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := &scriptedConsole{replies: []string{test.feed, test.owner, "yes", "yes"}}
			calls := 0
			exits := 0
			s := epmSession{game: &Game{client: c}, last: epmFeed{Sequence: 3, Tick: 100}, pid: test.pid, ready: true, busy: make(chan string)}
			s.play = func(exit bool) (int, error) {
				if exit {
					exits++
					if len(c.commands) < 3 || !strings.Contains(c.commands[1], "p.print(") {
						t.Fatal("missing acknowledgement")
					}
				}
				calls++
				if calls == 1 {
					return test.pid, nil
				}
				return test.after, nil
			}
			if err := s.step(); err != nil || exits != map[bool]int{true: 1}[test.want] {
				t.Fatalf("%d exits, %v", exits, err)
			}
		})
	}
}

func TestEPMBacklogAndBatch(t *testing.T) {
	c := &scriptedConsole{replies: []string{`{"ok":true,"result":{"sequence":10,"tick":100,"heard":[{"seq":10,"tick":100,"who":"","message":"EPM exit game"}]}}`}}
	s := epmSession{game: &Game{client: c}, dir: t.TempDir(), play: func(exit bool) (int, error) {
		if exit {
			t.Fatal("unexpected exit")
		}
		return 5, nil
	}}
	if err := s.step(); err != nil || len(c.commands) != 1 {
		t.Fatal("replayed startup")
	}
	s.busy = make(chan string)
	who := ""
	f := epmFeed{Sequence: 21, Tick: 110}
	for i := uint64(10); i <= 21; i++ {
		f.Heard = append(f.Heard, epmLine{Seq: i, Tick: 105, Who: &who, Message: "hello"})
	}
	raw, _ := json.Marshal(Reply{OK: true, Result: mustEPMJSON(t, f)})
	c.replies = []string{string(raw)}
	c.replies = append(c.replies, "yes")
	if err := s.step(); err != nil || len(s.pending) != 5 || len(c.commands) != 3 {
		t.Fatal(err, len(s.pending), len(c.commands))
	}
	s.history = []epmExchange{{Chat: s.pending}}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(s.dir, "latest.json")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(err)
	}
}

func mustEPMJSON(t *testing.T, v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestEPMRPCRejectTools(t *testing.T) {
	var out strings.Builder
	_, err := epmRPC(json.NewEncoder(&out), json.NewDecoder(strings.NewReader(`{"id":1}{"id":2,"result":{"thread":{"id":"123"}}}{"method":"item/completed","params":{"item":{"type":"commandExecution"}}}`)), "/tmp", "hello")
	if err == nil || !strings.Contains(out.String(), `"isolatedDynamicTools":true`) {
		t.Fatal("missing isolation")
	}
}

// Optional live probe only reads chat metadata and verifies the recipient.
// Empty messages exercise the guard without calling player.print.
func TestEPMLiveReadOnly(t *testing.T) {
	if os.Getenv("EPM_LIVE_READ_ONLY") != "1" {
		t.Skip()
	}
	pid, err := epmPlay(false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("managed pid %d", pid)
	pass, err := os.ReadFile(filepath.Join(home(), ".local/share/crewmate-campaign/rcon-password"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Dial("127.0.0.1:27016", strings.TrimSpace(string(pass)), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := epmSession{game: &Game{client: c}}
	raw, err := s.game.Call("chat_after", epmMap{"sequence": 1 << 40})
	if err != nil {
		t.Fatal("chat metadata unavailable")
	}
	var feed epmFeed
	if err = json.Unmarshal(raw, &feed); err != nil || len(feed.Heard) != 0 {
		t.Fatal("expected empty chat feed", err)
	}
	t.Log("normalized empty chat response", string(raw))
	for _, who := range []string{"quartermeat", ""} {
		ok, err := s.private(who, "", true)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("sole recipient %q verified %t", who, ok)
	}
}
