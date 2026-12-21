package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAddressedBotMailbox(t *testing.T) {
	c := &scriptedConsole{replies: []string{"no", "yes", "yes", "yes"}}
	root := filepath.Join(t.TempDir(), "bot-chat")
	s := epmSession{game: &Game{client: c}, botDir: root}
	for _, who := range []string{"outsider", "quartermeat", "quartermeat"} {
		if err := s.botCommand(who, "mate", "check iron production"); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, "mate"))
	if len(entries) != 1 {
		t.Fatalf("expected one verified request, got %v", entries)
	}
	file := filepath.Join(root, "mate", entries[0].Name())
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var req botLetter
	if err = json.Unmarshal(data, &req); err != nil || req.Text != "check iron production" || req.Body != "mate" || req.Who != "quartermeat" {
		t.Fatal(req, err)
	}
	reply := strings.TrimSuffix(file, ".json") + ".reply.json"
	write := func(b botLetter) {
		raw, _ := json.Marshal(b)
		if err := os.WriteFile(reply, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	req.Text = "I checked the iron line."
	req.Body = "guard"
	write(req)
	if err = s.botReplies(); err != nil || len(c.commands) != 3 {
		t.Fatal(err, c.commands)
	}
	req.Body = "mate"
	write(req)
	resumed := epmSession{game: s.game, botDir: root}
	if err = resumed.botReplies(); err != nil || len(c.commands) != 4 {
		t.Fatal(err, c.commands)
	}
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("request survived delivery")
	}
	req.Created = time.Now().Add(-31 * time.Minute).Unix()
	data, _ = json.Marshal(req)
	os.WriteFile(file, data, 0600)
	write(req)
	if err = resumed.botReplies(); err != nil || len(c.commands) != 4 {
		t.Fatal("stale reply delivered", err)
	}
}

func TestIntegrationBotOrigin(t *testing.T) {
	if os.Getenv("CREWMATE_INTEGRATION") == "" {
		t.Skip("set CREWMATE_INTEGRATION=1")
	}
	g := hostTestFixture(t, `{"seed":1816403792}`, func(source, work string) string {
		dir := filepath.Join(work, "bot-fixture")
		if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "script", "senses.lua")
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		lua := strings.Replace(string(src), "event.player_index and game.get_player(event.player_index)", "event.player", 1)
		lua = strings.Replace(lua, "return Senses\n", `
remote.add_interface("bot_fixture",{chat=function(name,text)
 script.get_event_handler(defines.events.on_console_chat){player=name and {name=name} or nil,message=text}
end})
return Senses
`, 1)
		if err = os.WriteFile(file, []byte(lua), 0644); err != nil {
			t.Fatal(err)
		}
		return dir
	})
	_, err := g.exec(`/sc for _,n in ipairs({false,"outsider","quartermeat"}) do remote.call("bot_fixture","chat",n,"Mate, check iron production") end rcon.print("yes")`)
	if err != nil {
		t.Fatal(err)
	}
	get := func(fn string) epmFeed {
		raw, err := g.Call(fn, epmMap{})
		var f epmFeed
		if err != nil || json.Unmarshal(raw, &f) != nil {
			t.Fatalf("%s %v", raw, err)
		}
		return f
	}
	if f := get("epm_chat_after"); len(f.Heard) != 1 || f.Heard[0].Bot != "mate" || f.Heard[0].Message != "check iron production" {
		t.Fatal(f)
	}
	if f := get("chat_after"); len(f.Heard) != 0 {
		t.Fatal("leaked addressed chat", f)
	}
}

func TestConversationAddress(t *testing.T) {
	var c botConversation
	now := time.Now()
	for _, tt := range []struct{ owner, bot, msg, want, text string }{
		{"", "", "what next?", "crew", "what next?"},
		{"", "", "Guard how are we doing?", "guard", "how are we doing?"},
		{"", "", "and repairs?", "guard", "and repairs?"},
		{"", "mate", "hello", "mate", "hello"},
		{"", "", "guard the lab", "mate", "guard the lab"},
		{"", "", "Crew is busy", "mate", "Crew is busy"},
		{"", "", "Crew tell me more", "crew", "tell me more"},
		{"", "brute", "status", "brute", "status"},
		{"quartermeat", "", "what next?", "crew", "what next?"},
	} {
		body, msg := c.address(tt.owner, tt.bot, tt.msg, now)
		if body != tt.want || msg != tt.text {
			t.Fatalf("%+v got %q %q", tt, body, msg)
		}
		if tt.owner == "quartermeat" && len(c.history) != 0 {
			t.Fatal("owner history leaked")
		}
		c.remember(msg)
		now = now.Add(time.Second)
	}
	for i := 0; i < 20; i++ {
		c.remember("line")
	}
	if len(c.history) != 8 {
		t.Fatal(c.history)
	}
	c.address("quartermeat", "guard", "hello", now)
	if body, _ := c.address("quartermeat", "", "hello", now.Add(botIdle)); body != "crew" || len(c.history) > 0 {
		t.Fatal(c)
	}
}

func oneLetter(t *testing.T, dir, body string) botLetter {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, body, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("inbox %s: %v %v", body, files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var b botLetter
	if err = json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestManagedFreeChat(t *testing.T) {
	c := &scriptedConsole{}
	pid := 55
	s := epmSession{game: &Game{client: c}, play: func(bool) (int, error) { return pid, nil }, botDir: filepath.Join(t.TempDir(), "bot-chat"), ready: true, pid: pid}
	step := func(sequence int, lines string, answers ...string) {
		t.Helper()
		feed := `{"ok":true,"result":{"sequence":` + strconv.Itoa(sequence) + `,"tick":10,"heard":[` + lines + `]}}`
		c.replies = append([]string{feed}, answers...)
		if err := s.step(); err != nil || len(c.replies) != 0 {
			t.Fatalf("step %d: %v %v", sequence, err, c.replies)
		}
	}
	step(6, `{"seq":1,"tick":10,"who":"other","message":"hi"},
        {"seq":2,"tick":10,"who":"quartermeat","handled":true,"message":"come"},
        {"seq":3,"tick":10,"who":"quartermeat","direct":true,"message":"private"},
        {"seq":4,"tick":10,"who":"quartermeat","message":"EPM, help"},
        {"seq":5,"tick":10,"who":"","message":"unverified"},
        {"seq":6,"tick":10,"who":"quartermeat","message":"what next?"}`,
		"yes", "yes", "yes", "yes", "no", "yes", "yes")
	req := oneLetter(t, s.botDir, "crew")
	if req.Text != "what next?" || len(req.History) != 0 || req.Session == "" || req.CreatedNS == 0 || len(s.pending) > 0 {
		t.Fatal(req)
	}
	reply := filepath.Join(s.botDir, "crew", req.ID+".reply.json")
	if err := os.WriteFile(reply, []byte(`{"id":"`+req.ID+`","body":"crew","text":"More iron."}`), 0600); err != nil {
		t.Fatal(err)
	}
	step(7, `{"seq":7,"tick":10,"who":"quartermeat","bot":"guard","message":"are we safe?"}`, "yes", "yes", "yes")
	next := oneLetter(t, s.botDir, "guard")
	if next.Session != req.Session || strings.Join(next.History, "|") != "Owner to crew: what next?|Crew: More iron." {
		t.Fatal(next)
	}
	step(8, `{"seq":8,"tick":10,"who":"quartermeat","bot":"brute","message":"how did that go?"}`, "yes", "yes")
	brute := oneLetter(t, s.botDir, "crew")
	if brute.Topic != "brute" || brute.Body != "crew" {
		t.Fatal(brute)
	}
	step(9, `{"seq":9,"tick":10,"who":"quartermeat","message":"pause"}`, "yes", `{"ok":true,"result":{"enabled":false}}`, "yes")
	if !strings.Contains(c.commands[len(c.commands)-2], "brute_stop") {
		t.Fatal("no Brute pause")
	}
	step(2, "")
	if s.conversation.session != "" {
		t.Fatal("rollback retained conversation")
	}
	s.conversation.address("quartermeat", "guard", "hello", time.Now())
	pid++
	step(3, "")
	if s.conversation.session != "" {
		t.Fatal("Play change retained conversation")
	}
}

func TestBotRollbackCutoff(t *testing.T) {
	for _, tt := range []struct {
		name      string
		seq, tick int
		rollback  bool
	}{
		{"sequence", 1, 11, true}, {"tick", 11, 1, true}, {"play change only", 11, 11, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			c := &scriptedConsole{replies: []string{fmt.Sprintf(`{"ok":true,"result":{"sequence":%d,"tick":%d}}`, tt.seq, tt.tick)}}
			s := epmSession{game: &Game{client: c}, play: func(bool) (int, error) { return 77, nil }, botDir: filepath.Join(root, "bot-chat"), ready: true, pid: 55, last: epmFeed{Sequence: 10, Tick: 10}}
			before := time.Now().UnixNano()
			if err := s.step(); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(root, ".chat-cutoff"))
			if !tt.rollback {
				if !os.IsNotExist(err) {
					t.Fatal("unexpected cutoff", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			stamp, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
			if err != nil || stamp < before || stamp > time.Now().UnixNano() {
				t.Fatal(stamp, err)
			}
			dir := filepath.Join(s.botDir, "crew")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for i, ns := range []int64{0, stamp - 1, stamp + 1} {
				id := fmt.Sprintf("%016x", i)
				letter := botLetter{ID: id, Body: "crew", Who: "quartermeat", Created: stamp / 1e9, CreatedNS: ns, Text: fmt.Sprintf("response%d", i)}
				if ns == 0 {
					letter.Created--
				}
				data, err := json.Marshal(letter)
				if err != nil {
					t.Fatal(err)
				}
				for _, ext := range []string{".json", ".reply.json"} {
					if err := os.WriteFile(filepath.Join(dir, id+ext), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			c.replies = []string{"yes"}
			if err := s.botReplies(); err != nil || len(c.commands) != 2 || !strings.Contains(c.commands[1], epmLiteral("[Factorio bridge] Crew: response2")) {
				t.Fatal(err, c.commands)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}
