package main

import (
	"os"
	"strings"
	"testing"
)

func TestConnected(t *testing.T) {
	const joined = " 17 Info ClientMultiplayerManager.cpp:610: UpdateTick(3) changing state from(WaitingForCommandToStartSendingTickClosures) to(InGame)\n"
	const graphics = "[FullScreen: true] 3440x1440\n"
	for _, tc := range []struct {
		log          string
		native, want bool
	}{
		{joined, false, true}, {joined, true, false}, {graphics + joined, true, true},
		{graphics + "llvmpipe\n" + joined, true, false}, {graphics + "to(InGame)", true, false},
		{strings.Replace(joined, "InGame", "ConnectedWaitingForMap", 1), false, false},
	} {
		if connected(tc.log, tc.native) != tc.want {
			t.Errorf("unexpected join: %+v", tc)
		}
	}
}
func TestPlay(t *testing.T) {
	dir := t.TempDir()
	old := []string{pilot, root, native, game, mods, helper}
	defer func() { pilot, root, native, game, mods, helper = old[0], old[1], old[2], old[3], old[4], old[5] }()
	pilot, root, native, game, mods, helper = dir, dir, dir+"/native", dir+"/game", dir+"/mods", dir+"/helper"
	for _, d := range []string{mods, dir + "/bin"} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{game, helper, mods + "/mod-list.json", pilot + "/bin/factorio-watch", dir + "/systemd-run", dir + "/systemctl"} {
		if err := os.WriteFile(file, []byte("#!/bin/sh\necho inactive\necho \"$@\" >> $LOG\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dir+"/pactl", []byte(`#!/bin/sh
case "$3" in
sink-inputs) echo '[{"sink":95,"properties":{"application.name":"Spotify"}}]';;
sinks) echo '[{"index":95,"name":"test_sink"}]';;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOG", dir+"/calls")
	t.Setenv("PATH", dir)
	if err := play(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dir + "/calls")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"ExecStopPost=", "ExecStartPost=", "ExecStartPre=", "--no-block", "--fullscreen", "--force-graphics-preset very-high", "--mp-connect " + endpoint, "DISPLAY=:0", "--setenv=SDL_VIDEO_MINIMIZE_ON_FOCUS_LOSS=0", "--setenv=PULSE_SINK=test_sink"} {
		if !strings.Contains(string(data), flag) {
			t.Fatal(flag)
		}
	}
	cfg, err := os.ReadFile(native + "/config.ini")
	if err != nil || !strings.Contains(string(cfg), soundDefaults) {
		t.Fatal("missing sound defaults", err)
	}
	for _, setting := range []string{"[graphics]\nfull-screen=true\nminimize-on-focus-loss=false", "walking-sound-volume=0.50", "music-muted=true", "game-effects-volume=1"} {
		if !strings.Contains(string(cfg), setting) {
			t.Errorf("missing %q", setting)
		}
	}
	if strings.Contains(string(data), "--disable-audio") {
		t.Fatal("audio disabled")
	}
}

func TestSpotifySink(t *testing.T) {
	const devices = `[{"index":57,"name":"hardware"},{"index":95,"name":"easyeffects_sink"}]`
	for _, tc := range []struct{ inputs, sinks, want string }{
		{`[{"sink":57,"properties":{"application.name":"Spotify"}},{"sink":95,"properties":{"application.name":"other"}}]`, devices, "hardware"},
		{`[{"sink":57,"corked":true,"properties":{"application.name":"Spotify"}},{"sink":95,"properties":{"application.name":"spotify"}}]`, devices, "easyeffects_sink"},
		{"[]", devices, "easyeffects_sink"},
		{"[]", "[]", ""},
		{"", "", ""},
	} {
		if got := spotifySink([]byte(tc.inputs), []byte(tc.sinks)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.inputs, got, tc.want)
		}
	}
}
