// Keep the owner's Factorio window present while the private client runs.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type desktop struct {
	Available bool
	Display   string
	Current   int   `json:"current_desktop"`
	Free      []int `json:"free_cells"`
	Cells     []struct {
		Index  int
		Bounds struct{ X, Y, Width, Height int }
	}
	Windows []struct {
		ID    string
		Cells []int
	}
}

func (d desktop) geometry() string {
	if !d.Available || d.Display != ":0" || len(d.Windows) >= 8 {
		return ""
	}
	for _, cell := range d.Cells {
		b := cell.Bounds
		if slices.Contains(d.Free, cell.Index) && b.Width > 2 && b.Height > 2 {
			return fmt.Sprintf("%dx%d+%d+%d", b.Width-2, b.Height-2, b.X, b.Y)
		}
	}
	return ""
}

func args(pid string) []string {
	data, _ := os.ReadFile(filepath.Join("/proc", pid, "cmdline"))
	return strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
}

func clientPID(root string) string {
	var client string
	for name, marker := range map[string]string{"client": filepath.Join(root, "client/config.ini"), "vnc": "-viewonly"} {
		data, err := os.ReadFile(filepath.Join(root, name+".pid"))
		pid := strings.TrimSpace(string(data))
		if err != nil || !slices.Contains(args(pid), marker) {
			return ""
		}
		if name == "client" {
			client = pid
		}
	}
	return client
}

// Recognize the existing manually launched viewer as well as our replacements.
func viewer(root string) (string, error) {
	out, err := exec.Command("pgrep", "-x", "vncviewer|xtigervncviewer").Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return "", nil
		}
		return "", err
	}
	for _, pid := range strings.Fields(string(out)) {
		a := args(pid)
		if slices.Contains(a, filepath.Join(root, "vncpasswd")) && slices.Contains(a, "localhost::5903") {
			return pid, nil
		}
	}
	return "", nil
}

func visible(d desktop, pid string) bool {
	out, _ := exec.Command("xdotool", "search", "--onlyvisible", "--all", "--pid", pid, "--name", "TigerVNC").Output()
	for _, id := range strings.Fields(string(out)) {
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			continue
		}
		for _, window := range d.Windows {
			if window.ID == fmt.Sprintf("0x%x", n) && len(window.Cells) == 1 {
				return true
			}
		}
	}
	return false
}

// With Kröhnkite active, several existing windows may expand to cover
// the grid. A free window slot can still be tiled by the window manager.
func (d desktop) expanded() string {
	if len(d.Cells) != 8 || len(d.Windows) == 0 || len(d.Windows) >= 8 || len(d.Free) != 0 {
		return ""
	}
	var used [8]bool
	candidate := -1
	for _, w := range d.Windows {
		if len(w.Cells) > 1 && candidate < 0 {
			candidate = w.Cells[0]
		}
		for _, i := range w.Cells {
			if i < 0 || i >= len(used) {
				return ""
			}
			used[i] = true
		}
	}
	if candidate < 0 || slices.Contains(used[:], false) {
		return ""
	}
	d.Free = []int{candidate}
	return d.geometry()
}

func launch(root, geometry string, tiled bool) error {
	// Carl detaches the child. Keep its cgroup alive and separately stoppable.
	exec.Command("systemctl", "--user", "stop", "factorio-watch-local.service").Run()
	exec.Command("systemctl", "--user", "reset-failed", "factorio-watch-local.service").Run()
	opts := []string{"--user", "--collect", "--unit=factorio-watch-local"}
	if !tiled {
		opts = append(opts, "-p", "Type=oneshot", "-p", "RemainAfterExit=yes",
			filepath.Join(os.Getenv("HOME"), ".local/bin/carl"), "gui", "--")
	}
	opts = append(opts, "/usr/bin/vncviewer",
		"-ViewOnly", "-RemoteResize=0", "-AcceptClipboard=0", "-SendClipboard=0", "-geometry", geometry,
		"-passwd", filepath.Join(root, "vncpasswd"), "localhost::5903")
	cmd := exec.Command("systemd-run", opts...)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func reconcile(root string, d desktop, pid string, open func(string, string, bool) error) string {
	if pid != "" {
		if visible(d, pid) {
			return "visible pid " + pid
		}
		return "viewer present but not verified in one cell, pid " + pid
	}
	g := d.geometry()
	tiled := false
	if candidate := d.expanded(); g == "" && candidate != "" {
		out, err := exec.Command("qdbus6", "org.kde.KWin", "/Scripting", "org.kde.kwin.Scripting.isScriptLoaded", "krohnkite").Output()
		if err == nil && strings.TrimSpace(string(out)) == "true" {
			g = candidate
			tiled = true
		}
	}
	if g == "" {
		return "waiting for a free desktop cell"
	}
	if err := open(root, g, tiled); err != nil {
		return err.Error()
	}
	return "starting viewer " + g
}

// A minimized viewer may still have a live process. Only replace our own
// window on the current workspace, never a viewer hidden by a workspace switch.
func hidden(d desktop, pid string) bool {
	out, err := exec.Command("xdotool", "search", "--all", "--pid", pid, "--name", "TigerVNC").Output()
	if err != nil || len(strings.Fields(string(out))) != 1 {
		return false
	}
	id := strings.TrimSpace(string(out))
	props, err := exec.Command("xprop", "-id", id, "_NET_WM_DESKTOP").Output()
	if err != nil || strings.TrimSpace(string(props)) != fmt.Sprintf("_NET_WM_DESKTOP(CARDINAL) = %d", d.Current) {
		return false
	}
	info, err := exec.Command("xwininfo", "-id", id).Output()
	return err == nil && strings.Contains(string(info), "Map State: IsUnMapped")
}

type monitor struct{ previous string }

func (m *monitor) changed(client string) bool {
	if client == "" {
		return false
	}
	old := m.previous
	m.previous = client
	return old != "" && old != client
}

func (m *monitor) check(root string) string {
	client := clientPID(root)
	if client == "" {
		return "waiting for private client and VNC"
	}
	out, err := exec.Command(filepath.Join(os.Getenv("HOME"), ".local/bin/carl"), "desktop").Output()
	var d desktop
	if err != nil || json.Unmarshal(out, &d) != nil || !d.Available || d.Display != ":0" {
		return "desktop unavailable"
	}
	pid, err := viewer(root)
	if err != nil {
		return err.Error()
	}
	changed := m.changed(client)
	if pid != "" && (changed || hidden(d, pid)) {
		group, _ := os.ReadFile(filepath.Join("/proc", pid, "cgroup"))
		if strings.HasSuffix(strings.TrimSpace(string(group)), "/factorio-watch-local.service") {
			if err := exec.Command("systemctl", "--user", "stop", "factorio-watch-local.service").Run(); err != nil {
				return err.Error()
			}
			// Refresh occupancy after the old window leaves the grid.
			return "refreshing viewer"
		}
	}
	return reconcile(root, d, pid, launch)
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "input" {
		os.Exit(input(os.Args[2]))
	}
	root := filepath.Join(os.Getenv("HOME"), ".local/state/factorio-view")
	last := ""
	var m monitor
	for {
		status := m.check(root)
		if status != last {
			log.Print(status)
			last = status
		}
		if status == "refreshing viewer" {
			time.Sleep(time.Second)
		} else {
			time.Sleep(10 * time.Second)
		}
	}
}
