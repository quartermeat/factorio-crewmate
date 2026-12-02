package main

import (
	"fmt"
	"strings"
	"time"
)

// A second daemon uses the same Game calls as Crew. It adds Mate to each
// remote argument at the RCON boundary, including anchor and error calls.
// Only Game.Call commands are rewritten; raw console commands pass through.
type bodyConsole struct {
	inner console
}

func (c *bodyConsole) Exec(command string) (string, error) {
	const marker = "helpers.json_to_table("
	start := strings.Index(command, marker)
	if start < 0 {
		return c.inner.Exec(command)
	}
	if !strings.HasSuffix(command, ")))") {
		return "", fmt.Errorf("unexpected remote call shape")
	}
	argument := command[start+len(marker) : len(command)-3]
	command = command[:start] + "(function() local a=helpers.json_to_table(" + argument +
		"); a=a or {}; a.body='mate'; return a end)()))"
	return c.inner.Exec(command)
}

func runMateDaemon(d *Daemon, stop <-chan struct{}) {
	interval := d.Interval
	if interval == 0 {
		interval = 2 * time.Second
	}
	for {
		select {
		case <-stop:
			return
		default:
		}
		client, err := Dial(d.Address, d.Password, 5*time.Second)
		if err == nil {
			game := &Game{client: &bodyConsole{inner: client}}
			if d.publishCatalogue(game) == nil {
				d.serve(game, stop, interval)
			}
			client.Close()
		}
		select {
		case <-stop:
			return
		case <-time.After(interval):
		}
	}
}
