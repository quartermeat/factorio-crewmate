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
	t.Setenv("LOG", dir+"/calls")
	t.Setenv("PATH", dir)
	if err := play(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dir + "/calls")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"ExecStopPost=", "ExecStartPost=", "ExecStartPre=", "--no-block", "--fullscreen", "--force-graphics-preset very-high", "--mp-connect " + endpoint, "DISPLAY=:0"} {
		if !strings.Contains(string(data), flag) {
			t.Fatal(flag)
		}
	}
	if strings.Contains(string(data), "--disable-audio") {
		t.Fatal("audio disabled")
	}
}
