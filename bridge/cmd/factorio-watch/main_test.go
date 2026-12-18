package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMissingViewer(t *testing.T) {
	var d desktop
	if err := json.Unmarshal([]byte(`{"available":true,"display":":0","cells":[{"index":0,"bounds":{"width":860,"height":698}},{"index":1,"bounds":{"x":860,"width":860,"height":698}}],"free_cells":[1]}`), &d); err != nil {
		t.Fatal(err)
	}
	var calls []string
	open := func(_, g string, _ bool) error { calls = append(calls, g); return nil }
	t.Setenv("PATH", t.TempDir())
	reconcile("", d, "123", open)
	reconcile("", d, "", open)
	d.Free = nil
	reconcile("", d, "", open)
	d.Free = []int{0, 1}
	reconcile("", d, "", open)
	if strings.Join(calls, " ") != "858x696+860+0 858x696+0+0" {
		t.Fatal(calls)
	}
}

// Exercise the restart hook without touching the real game, desktop or services.
func TestRestart(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"systemctl", "systemd-run", "go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho \"$@\" >> \"$LOG\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile("../../../scripts/pilot.sh")
	if err != nil {
		t.Fatal(err)
	}
	head, _, ok := strings.Cut(string(script), "case ${1:-} in")
	if !ok {
		t.Fatal("missing command dispatch")
	}
	cmd := exec.Command("/bin/bash", "-c", head+"\nstart_watch restart", "../../../scripts/pilot.sh")
	cmd.Env = []string{"PATH=" + dir + ":/usr/bin", "HOME=" + dir, "LOG=" + dir + "/calls"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	data, _ := os.ReadFile(dir + "/calls")
	for _, want := range []string{"stop factorio-watch-monitor.service", "stop factorio-watch-local.service", "--unit=factorio-watch-monitor"} {
		if !strings.Contains(string(data), want) {
			t.Fatal(string(data))
		}
	}
}

func TestClientChange(t *testing.T) {
	var m monitor
	if m.changed("1") || m.changed("1") || m.changed("") || !m.changed("2") || m.changed("2") {
		t.Fatal("expected one refresh across client downtime")
	}
}

func TestAutoTiling(t *testing.T) {
	var d desktop
	d.Available = true
	d.Display = ":0"
	for i := 0; i < 8; i++ {
		d.Cells = append(d.Cells, struct {
			Index  int
			Bounds struct{ X, Y, Width, Height int }
		}{Index: i})
		d.Cells[i].Bounds.Width = 860
		d.Cells[i].Bounds.Height = 698
		if i != 1 {
			d.Windows = append(d.Windows, struct {
				ID    string
				Cells []int
			}{Cells: []int{i}})
		}
	}
	d.Windows[0].Cells = []int{0, 1}
	if d.expanded() != "858x696+0+0" {
		t.Fatal("missing expanded pair")
	}
	// Six windows, including two double-width tiles, fill every geometry cell.
	d.Windows[1].Cells = []int{2, 3}
	d.Windows = append(d.Windows[:2], d.Windows[3:]...)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "qdbus6"), []byte("#!/bin/sh\necho true\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	calls := 0
	open := func(_, geometry string, tiled bool) error {
		calls++
		if geometry != "858x696+0+0" || !tiled {
			t.Fatal(geometry, tiled)
		}
		return nil
	}
	reconcile("", d, "", open)
	reconcile("", d, "123", open)
	full := d
	full.Windows = append(slices.Clone(d.Windows), d.Windows[0], d.Windows[1])
	full.Free = []int{0}
	reconcile("", full, "", open)
	if calls != 1 {
		t.Fatal("expected one new viewer", calls)
	}
	d.Windows[0].Cells = []int{0, 2}
	if d.expanded() != "" {
		t.Fatal("overlapping grid accepted")
	}
}
