package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"
)

// PulseAudio on PipeWire lets Play select a target without changing the
// desktop default, Spotify, or the silent spectator client.
const soundDefaults = `
[sound]
master-volume=1
master-muted=false
game-effects-volume=1
game-effects-muted=false
weapons-volume=0.88
explosions-volume=0.72
enemies-volume=0.77
gui-effects-volume=0.88
walking-sound-volume=0.50
environment-sounds-volume=0.99
alerts-volume=0.77
music-volume=0
music-muted=true
preferred-audio-driver=pulse-audio
`

func playSink() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	query := func(kind string) []byte {
		out, _ := exec.CommandContext(ctx, "pactl", "--format=json", "list", kind).Output()
		return out
	}
	return spotifySink(query("sink-inputs"), query("sinks"))
}

func spotifySink(inputs, sinks []byte) string {
	var streams []struct {
		Sink       uint32
		Corked     bool
		Properties map[string]any
	}
	var devices []struct {
		Index uint32
		Name  string
	}
	if json.Unmarshal(sinks, &devices) != nil {
		return ""
	}
	names := make(map[uint32]string)
	fallback := ""
	for _, d := range devices {
		names[d.Index] = d.Name
		if d.Name == "easyeffects_sink" {
			fallback = d.Name
		}
	}
	if json.Unmarshal(inputs, &streams) != nil {
		return fallback
	}
	for _, s := range streams {
		app, _ := s.Properties["application.name"].(string)
		if name := names[s.Sink]; name != "" && strings.EqualFold(app, "spotify") {
			if !s.Corked {
				return name
			}
			fallback = name
		}
	}
	return fallback
}
