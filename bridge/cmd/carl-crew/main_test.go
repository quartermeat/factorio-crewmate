package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func put(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateChat(t *testing.T) {
	root := filepath.Join(t.TempDir(), "desktop-chat")
	id, err := send(root, "ask", "Who is busy?")
	if err != nil {
		t.Fatal(err)
	}
	a, err := replies(root, id)
	if err != nil || len(a) != 1 || a[0].State != "pending" {
		t.Fatal(a, err)
	}
	for _, body := range []string{"crew", "guard"} {
		dir := filepath.Join(root, body)
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if body == "guard" {
			put(t, filepath.Join(dir, id+".json"), letter{ID: id, Who: "desktop", Body: body, Created: time.Now().Unix()})
		}
		put(t, filepath.Join(dir, id+".reply.json"), response{ID: id, Body: body, Text: "Ready"})
	}
	a, err = replies(root, id)
	if err != nil || len(a) != 2 || a[1].State != "answered" {
		t.Fatal(a, err)
	}
	next, err := send(root, "order", "Repair the wall")
	if err != nil {
		t.Fatal(err)
	}
	var req letter
	err = load(filepath.Join(root, "crew", next+".json"), &req)
	if err != nil || req.Mode != "order" || len(req.History) != 3 || req.History[2] != "guard: Ready" {
		t.Fatal(req, err)
	}
	put(t, filepath.Join(root, "..", ".chat-cutoff"), time.Now().UnixNano())
	if _, err := replies(root, id); err == nil {
		t.Fatal("read stale reply")
	}
	history, err := recent(root, time.Now())
	if err != nil || len(history) != 0 {
		t.Fatal(history, err)
	}
	if _, err = replies(root, id); err == nil {
		t.Fatal("old request survived")
	}
}

func TestRejectAndStale(t *testing.T) {
	root := t.TempDir()
	if _, err := replies(root, "../../abc"); err == nil {
		t.Fatal("unsafe path")
	}
	if _, err := send(root, "exec", "whatever"); err == nil {
		t.Fatal("unsafe mode")
	}
	if _, err := send(root, "ask", " "); err == nil {
		t.Fatal("blank message")
	}
	put(t, filepath.Join(root, "status.json"), status{At: time.Now().Unix() - 70, Tick: 50})
	s, err := sample(root)
	if err != nil || !s.Stale || s.Tick != 50 {
		t.Fatal(s, err)
	}
}
