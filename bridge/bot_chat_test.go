package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAddressedBotMailbox(t *testing.T) {
	c := &scriptedConsole{replies: []string{"no", "yes", "yes", "yes"}}
	root := t.TempDir()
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
