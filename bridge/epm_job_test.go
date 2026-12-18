package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEPMJobSmoke(t *testing.T) {
	parent := os.Getenv("EPM_JOB_SMOKE_PARENT")
	if parent == "" {
		t.Skip()
	}
	var buf [5]byte
	rand.Read(buf[:])
	ticket := epmTicket{ID: hex.EncodeToString(buf[:]), Request: "Investigate whether the owner's handcrafting could use the same 111-item limit as the pilots. Read only. No game changes."}
	t.Log(ticket.ID)
	id, err := ticket.launch(home()+"/.local/state/factorio-epm-chat", parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(id)
}

func jobFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestEPMWorkIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := home() + "/.local/state/factorio-view/native"
	jobFile(t, dir+"/join-start", "")
	log := " 2.1 Joining game IP ADDR:({127.0.0.1:34198})\n 3.1 Info ClientMultiplayerManager.cpp:610: UpdateTick(87) changing state from(Waiting) to(InGame)\n"
	for _, bad := range []string{strings.Replace(log, "127.0.0.1", "127.0.0.2", 1), log + "Info ClientMultiplayerManager.cpp:610: changing state from(InGame) to(Disconnected)"} {
		jobFile(t, dir+"/factorio-current.log", bad)
		if nativeReady(dir) {
			t.Fatal("bad session")
		}
	}
	jobFile(t, dir+"/factorio-current.log", log)
	for _, tt := range []struct {
		pid         int
		answer, msg string
		want        int
	}{
		{7, "yes", "EPM, work improve the pilot", 1},
		{8, "yes", "EPM, work improve the pilot", 0},
		{7, "no", "EPM, work improve the pilot", 0},
		{7, "yes", "EPM, work improve the pilot?", 0},
		{7, "yes", "'EPM, work improve the pilot'", 0},
		{7, "yes", "EPM, status", 0},
	} {
		q, err := openEPMQueue(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		feed := `{"ok":true,"result":{"sequence":4,"tick":130,"heard":[{"seq":4,"tick":125,"who":"","message":"` + tt.msg + `"}]}}`
		c := &scriptedConsole{replies: []string{feed, tt.answer, "yes"}}
		p := 7
		s := epmSession{game: &Game{client: c}, jobs: q, ready: true, pid: 7, busy: make(chan string), play: func(bool) (int, error) { old := p; p = tt.pid; return old, nil }}
		if err := s.step(); err != nil || len(q.tickets) != tt.want {
			t.Fatal(tt, err, q.tickets)
		}
	}
}

func TestEPMWorkRecovery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	q, err := openEPMQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := q.add("", "read recipes")
	if q.add("", "read recipes") != first || len(q.tickets) != 1 {
		t.Fatal("duplicate")
	}
	for _, task := range []string{"one", "two", "three", "four"} {
		q.add("", task)
	}
	if len(q.tickets) != 4 {
		t.Fatal("queue limit")
	}
	ticket := q.first()
	fake := home() + "/.local/bin/agent-bridge"
	jobFile(t, fake, "#!/bin/sh\necho '[]'\n")
	q.launch = func(epmTicket) (string, error) { return "", errors.New("failure") }
	q.advance()
	if !strings.Contains(q.status("", ticket.ID), "unconfirmed") {
		t.Fatal(q.tickets)
	}
	ticket = q.first()
	ticket.State = "dispatching"
	if !q.replace(ticket) {
		t.Fatal("save")
	}
	q, err = openEPMQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	q.launch = func(epmTicket) (string, error) { t.Fatal("duplicate launch"); return "", nil }
	id := "20261218T015839-238788"
	j := epmBridgeJob{ID: id, Cwd: ticket.tree(), Sandbox: "workspace-write", Agent: "codex", Role: "coder", Status: "completed", Result: home() + "/.local/state/agent-bridge/jobs/" + id + "/result.txt"}
	data, _ := json.Marshal(j)
	jobFile(t, fake, "#!/bin/sh\nif [ \"$1\" = list ];then echo '["+string(data)+"]';else echo '"+string(data)+"';fi\n")
	q.advance()
	if q.first().Job != id {
		t.Fatal(q.tickets)
	}
	jobFile(t, ticket.report(), "private evidence")
	jobFile(t, j.Result, "report: v2\nstatus: done\nsummary: private\nchecks: pass\ndetail: "+ticket.report())
	q.advance()
	msg := q.status("", ticket.ID)
	if !strings.Contains(msg, "Pending EPM review") || strings.Contains(msg, "private") || strings.Contains(q.status("other", ""), ticket.ID) {
		t.Fatal(msg)
	}
}
