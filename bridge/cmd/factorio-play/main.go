// factorio-play switches the campaign's single Steam identity between displays.
// The game is systemd's main process. Startup includes the actual multiplayer
// handshake, and ExecStopPost repairs the observer even after a startup failure.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	unit     = "factorio-play.service"
	monitor  = "factorio-watch-monitor.service"
	viewer   = "factorio-watch-local.service"
	endpoint = "127.0.0.1:34198"
)

var (
	home   = os.Getenv("HOME")
	root   = home + "/.local/state/factorio-view"
	native = root + "/native"
	pilot  = home + "/.local/state/factorio-pilot"
	game   = home + "/.steam/steam/steamapps/common/Factorio/bin/x64_/factorio"
	helper = home + "/worktrees/factorio-live-view/scripts/factorio-view.py"
	mods   = home + "/.local/share/crewmate-campaign/mods"
)

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func state() (string, error) {
	data, err := exec.Command("systemctl", "--user", "show", unit, "-p", "ActiveState", "--value").Output()
	return strings.TrimSpace(string(data)), err
}

func status() error {
	s, err := state()
	if err != nil {
		return err
	}
	pid := "-1"
	switch s {
	case "inactive", "failed":
		pid = "0"
	case "active":
		data, err := exec.Command("systemctl", "--user", "show", unit, "-p", "MainPID", "--value").Output()
		if err != nil {
			return err
		}
		if p := strings.TrimSpace(string(data)); p != "0" {
			pid = p
		}
	}
	fmt.Println(pid)
	return nil
}

func play() error {
	lock, err := os.OpenFile(pilot+"/play.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("campaign restart in progress: %w", err)
	}
	s, err := state()
	if err != nil {
		return err
	}
	if s != "inactive" && s != "failed" {
		return fmt.Errorf("play is %s", s)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	for _, path := range []string{game, helper, mods + "/mod-list.json", root + "/mods/mod-list.json", pilot + "/bin/factorio-watch"} {
		if _, err := os.Stat(path); err != nil {
			return err
		}
	}
	if err = os.MkdirAll(native, 0700); err != nil {
		return err
	}
	cfg := "[path]\nread-data=__PATH__executable__/../../data\nwrite-data=" + native + "\n\n[graphics]\nfull-screen=true\nminimize-on-focus-loss=false\n" + soundDefaults
	if _, err = os.Stat(native + "/config.ini"); os.IsNotExist(err) {
		if err = os.WriteFile(native+"/config.ini", []byte(cfg), 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err = os.WriteFile(native+"/join-start", nil, 0600); err != nil {
		return err
	}
	if err = os.WriteFile(native+"/steam_appid.txt", []byte("427520\n"), 0600); err != nil {
		return err
	}
	args := []string{"--user", "--collect", "--no-block", "--unit=" + unit,
		"--working-directory=" + native, "--setenv=DISPLAY=:0", "--setenv=SDL_VIDEO_MINIMIZE_ON_FOCUS_LOSS=0", "--setenv=SteamAppId=427520", "--setenv=SteamGameId=427520",
		"-p", "UnsetEnvironment=LIBGL_ALWAYS_SOFTWARE WAYLAND_DISPLAY", "-p", "TimeoutStartSec=150", "-p", "TimeoutStopSec=150",
		"-p", "ExecStartPre=" + self + " prepare", "-p", "ExecStartPost=" + self + " joined", "-p", "ExecStopPost=" + self + " restore"}
	if sink := playSink(); sink != "" {
		args = append(args, "--setenv=PULSE_SINK="+sink)
	}
	return run("systemd-run", append(args,
		game, "--config", native+"/config.ini", "--mod-directory", root+"/mods", "--fullscreen", "--force-graphics-preset", "very-high", "--video-memory-usage", "all", "--mp-connect", endpoint)...)
}

func privatePID() string {
	data, _ := os.ReadFile(root + "/client.pid")
	pid := strings.TrimSpace(string(data))
	if n, err := strconv.Atoi(pid); err != nil || n < 2 {
		return ""
	}
	cmd, _ := os.ReadFile("/proc/" + pid + "/cmdline")
	args := strings.Split(string(cmd), "\x00")
	if filepath.Base(args[0]) == "factorio" && slices.Contains(args, root+"/client/config.ini") && slices.Contains(args, endpoint) {
		return pid
	}
	return ""
}

func prepare() error {
	pid := privatePID()
	if pid == "" {
		return errors.New("missing managed observer")
	}
	group, err := os.ReadFile("/proc/" + pid + "/cgroup")
	if err != nil {
		return err
	}
	service := filepath.Base(strings.TrimSpace(string(group)))
	if !strings.HasPrefix(service, "factorio-client-local-") || !strings.HasSuffix(service, ".service") {
		return errors.New("unmanaged observer")
	}
	clients, err := exec.Command("pgrep", "-x", "factorio").Output()
	if err != nil {
		return err
	}
	for _, other := range strings.Fields(string(clients)) {
		if other == pid {
			continue
		}
		args, err := os.ReadFile("/proc/" + other + "/cmdline")
		if err != nil || !slices.Contains(strings.Split(string(args), "\x00"), "--start-server") {
			return errors.New("another Factorio client is active")
		}
	}
	if err = exec.Command(home+"/.local/bin/carl", "desktop").Run(); err != nil {
		return err
	}
	if err = run("systemctl", "--user", "stop", monitor); err != nil {
		return err
	}
	if exec.Command("systemctl", "--user", "is-active", "--quiet", viewer).Run() == nil {
		if err = run("systemctl", "--user", "stop", viewer); err != nil {
			return err
		}
	}
	if err = run("systemctl", "--user", "stop", service); err != nil {
		return err
	}
	if privatePID() != "" {
		return errors.New("observer still running")
	}
	return nil
}

func connected(data string, fullscreen bool) bool {
	for _, line := range strings.Split(data, "\n") {
		if strings.Contains(line, "Info ClientMultiplayerManager.cpp:") && strings.Contains(line, "changing state from(") && strings.HasSuffix(line, " to(InGame)") {
			return !fullscreen || (strings.Contains(data, "[FullScreen: true]") && strings.Contains(data, "3440x1440") && !strings.Contains(data, "llvmpipe"))
		}
	}
	return false
}

func join(dir string, since time.Time) error {
	path := dir + "/factorio-current.log"
	for limit := time.Now().Add(110 * time.Second); time.Now().Before(limit); time.Sleep(time.Second) {
		if info, err := os.Stat(path); err == nil && info.ModTime().After(since) {
			data, _ := os.ReadFile(path)
			if connected(string(data), dir == native) {
				log.Print("joined on ", dir)
				return nil
			}
		}
	}
	return fmt.Errorf("join not verified in %s", path)
}

func restore() error {
	started := time.Now()
	launch := privatePID() == ""
	if launch {
		if err := run("systemd-run", "--user", "--collect", fmt.Sprintf("--unit=factorio-client-local-%d", started.UnixNano()), "-p", "Type=oneshot", "-p", "RemainAfterExit=yes", "/usr/bin/python3", helper, "client", "--mods", mods, "--width", "858", "--height", "696"); err != nil {
			return err
		}
	}
	if exec.Command("systemctl", "--user", "is-active", "--quiet", monitor).Run() != nil {
		if err := run("systemd-run", "--user", "--unit="+monitor, "--working-directory="+pilot+"/bin", "-p", "Restart=always", "-p", "RestartSec=10", pilot+"/bin/factorio-watch"); err != nil {
			return err
		}
	}
	if launch {
		return join(root+"/client", started)
	}
	return nil
}

func dispatch(command string) error {
	if command == "prepare" || command == "joined" || command == "restore" {
		group, err := os.ReadFile("/proc/self/cgroup")
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(group)), "/"+unit) {
			return errors.New("only available inside " + unit)
		}
	}
	switch command {
	case "status":
		return status()
	case "play":
		return play()
	case "spectate":
		s, err := state()
		if err != nil || s == "inactive" || s == "failed" || s == "deactivating" {
			return err
		}
		return run("systemctl", "--user", "stop", "--no-block", unit)
	case "prepare":
		return prepare()
	case "joined":
		info, err := os.Stat(native + "/join-start")
		if err != nil {
			return err
		}
		return join(native, info.ModTime())
	case "restore":
		return restore()
	}
	return errors.New("usage: factorio-play play|spectate|status")
}
func main() {
	if err := dispatch(strings.Join(os.Args[1:], " ")); err != nil {
		log.Fatal(err)
	}
}
