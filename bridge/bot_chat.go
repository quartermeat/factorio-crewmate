package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var pilotBodies = []string{"crew", "mate", "guard"}
var botID = regexp.MustCompile("^[0-9a-f]{16}$")

type botLetter struct {
	ID      string `json:"id"`
	Body    string `json:"body"`
	Text    string `json:"text"`
	Who     string `json:"who"`
	Created int64  `json:"created"`
}

func botDirectory() string {
	base := os.Getenv("CREWMATE_PILOT_HOME")
	if base == "" {
		base = filepath.Join(home(), ".local/state/factorio-pilot")
	}
	return filepath.Join(base, "bot-chat")
}

func (s *epmSession) botCommand(who, body, msg string) error {
	switch body {
	case "crew", "mate", "guard", "brute":
	default:
		return nil
	}
	ok, err := s.private(who, "", false)
	if err != nil || !ok {
		return err
	}
	name := strings.ToUpper(body[:1]) + body[1:]
	command := strings.TrimRight(strings.ToLower(strings.TrimSpace(msg)), "?.!")
	var answer string
	switch {
	case body == "brute":
		method := ""
		switch command {
		case "status", "what are you doing":
			method = "brute_status"
		case "start", "resume":
			method = "brute_start"
		case "pause", "stop":
			method = "brute_stop"
		}
		if method == "" {
			answer = "Commands: status, start, pause."
			break
		}
		raw, err := s.game.Call(method, epmMap{})
		var result struct {
			Enabled bool
			Trials  int
			Reason  string
			Active  *struct{ Key string }
		}
		if err != nil || json.Unmarshal(raw, &result) != nil {
			answer = "Controller unavailable."
			break
		}
		state := "paused"
		if result.Enabled {
			state = "running"
		}
		answer = fmt.Sprintf("%s, %d trials. %s", state, result.Trials, result.Reason)
		if result.Active != nil {
			answer += " Current trial " + result.Active.Key
		}
	case command == "status" || command == "what are you doing":
		raw, err := s.game.Call("status", epmMap{"body": body})
		var status struct {
			Body *struct {
				Missing  bool
				Health   float64
				Doing    string
				Position struct{ X, Y float64 }
			}
		}
		if err != nil || json.Unmarshal(raw, &status) != nil || status.Body == nil {
			answer = "Status unavailable."
			break
		}
		b := status.Body
		if b.Missing {
			answer = "No character currently present."
			break
		}
		answer = fmt.Sprintf("%.0f HP at (%.0f, %.0f). %s", b.Health, b.Position.X, b.Position.Y, b.Doing)
	default:
		dir := filepath.Join(s.botDir, body)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		count := 0
		for _, e := range entries {
			if botID.MatchString(strings.TrimSuffix(e.Name(), ".json")) {
				count++
			}
		}
		if count >= 32 {
			answer = "Inbox full. Try again after a reply."
			break
		}
		var id [8]byte
		if _, err := rand.Read(id[:]); err != nil {
			return err
		}
		letter := botLetter{hex.EncodeToString(id[:]), body, epmText(msg), who, time.Now().Unix()}
		data, err := json.Marshal(letter)
		if err != nil {
			return err
		}
		tmp, err := os.CreateTemp(dir, ".pending-")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.Write(data)
		closeErr := tmp.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Rename(tmp.Name(), filepath.Join(dir, letter.ID+".json")); err != nil {
			return err
		}
		answer = "Queued for " + name + "."
	}
	_, err = s.private(who, name+": "+epmText(answer), false)
	return err
}

func (s *epmSession) botReplies() error {
	for _, body := range pilotBodies {
		dir := filepath.Join(s.botDir, body)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			id := strings.TrimSuffix(e.Name(), ".json")
			if !strings.HasSuffix(e.Name(), ".json") || !botID.MatchString(id) {
				continue
			}
			base := filepath.Join(dir, id)
			data, err := os.ReadFile(base + ".json")
			if err != nil {
				return err
			}
			var req botLetter
			if json.Unmarshal(data, &req) != nil || req.Body != body || req.ID != id {
				continue
			}
			if time.Now().Unix()-req.Created <= 1800 {
				data, err = os.ReadFile(base + ".reply.json")
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return err
				}
				var reply botLetter
				if json.Unmarshal(data, &reply) != nil || reply.ID != id || reply.Body != body || epmText(reply.Text) == "" {
					continue
				}
				ok, err := s.private(req.Who, strings.ToUpper(body[:1])+body[1:]+": "+epmText(reply.Text), false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			for _, suffix := range []string{".json", ".reply.json", ".claimed", ".claim"} {
				if err := os.Remove(base + suffix); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
	}
	return nil
}
