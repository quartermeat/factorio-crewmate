package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var pilotBodies = []string{"crew", "mate", "guard"}
var botID = regexp.MustCompile("^[0-9a-f]{16}$")

type botLetter struct {
	ID        string   `json:"id"`
	Body      string   `json:"body"`
	Text      string   `json:"text"`
	Who       string   `json:"who"`
	Created   int64    `json:"created"`
	CreatedNS int64    `json:"created_ns"`
	Session   string   `json:"session"`
	Topic     string   `json:"topic,omitempty"`
	History   []string `json:"history,omitempty"`
}

func botDirectory() string {
	base := os.Getenv("CREWMATE_PILOT_HOME")
	if base == "" {
		base = filepath.Join(home(), ".local/state/factorio-pilot")
	}
	return filepath.Join(base, "bot-chat")
}

const botIdle = 3 * time.Minute

// Only the verified owner can speak. Never carry history across a change
// of player identity, even between the named and blank owner aliases.
type botConversation struct {
	who, to, session string
	last             time.Time
	history          []string
}

func (c *botConversation) remember(line string) {
	c.history = append(c.history, epmText(line))
	if len(c.history) > 8 {
		c.history = c.history[len(c.history)-8:]
	}
}

// The mod strips comma/colon addresses. For bare names, recognize direct
// speech without interpreting "Guard is busy" or "guard the factory" as a switch.
var spokenAddress = regexp.MustCompile(`(?i)^(crew|guard|mate|brute) +((?:how|what|where|when|why|which|who|can|could|would|will|do|did|are|have|please|tell|ask|check|status|hello|hey|hi|start|resume|pause|stop|repair|reload|bring|fetch|deliver|mine)\b.*)$`)

func (c *botConversation) address(who, body, msg string, now time.Time) (string, string) {
	if c.who != who || c.session == "" || now.Sub(c.last) >= botIdle {
		*c = botConversation{who: who, to: "crew", session: strconv.FormatInt(now.UnixNano(), 10)}
	}
	if body == "" {
		if match := spokenAddress.FindStringSubmatch(msg); match != nil {
			body, msg = strings.ToLower(match[1]), match[2]
		}
	}
	if body != "" {
		c.to = body
	}
	c.last = now
	return c.to, msg
}

func (s *epmSession) botCommand(who, body, msg string) error {
	switch body {
	case "", "crew", "mate", "guard", "brute":
	default:
		return nil
	}
	ok, err := s.private(who, "", false)
	if err != nil || !ok {
		return err
	}
	now := time.Now()
	body, msg = s.conversation.address(who, body, msg, now)
	recipient := body
	command := strings.TrimRight(strings.ToLower(strings.TrimSpace(msg)), "?.!")
	var topic, method string
	if body == "brute" {
		switch command {
		case "status", "what are you doing":
			method = "brute_status"
		case "start", "resume", "stop", "pause":
			if !strings.Contains(msg, "?") {
				method = "brute_stop"
				if command == "start" || command == "resume" {
					method = "brute_start"
				}
			}
		}
		if method == "" {
			body, topic = "crew", "brute"
		}
	}
	name := strings.ToUpper(body[:1]) + body[1:]
	queued := false
	var answer string
	switch {
	case method != "":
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
		letter := botLetter{ID: hex.EncodeToString(id[:]), Body: body, Text: epmText(msg), Who: who, Created: now.Unix(),
			CreatedNS: now.UnixNano(), Session: s.conversation.session, Topic: topic, History: s.conversation.history}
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
		queued = true
		answer = "Queued for " + name + "."
	}
	s.conversation.remember("Owner to " + recipient + ": " + msg)
	ok, err = s.private(who, name+": "+epmText(answer), false)
	if ok && !queued {
		s.conversation.remember(name + ": " + answer)
	}
	return err
}

// The pilots and listener share a cutoff so queued work from an older
// timeline stays invalid even after a process restart.
func markBotRollback(dir string) error {
	root := filepath.Dir(dir)
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root, ".chat-cutoff-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = fmt.Fprintln(tmp, time.Now().UnixNano())
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(root, ".chat-cutoff"))
}

func (s *epmSession) botReplies() error {
	var cutoff int64
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(s.botDir), ".chat-cutoff"))
	if err == nil {
		cutoff, err = strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}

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
			ttl := int64(1800)
			if req.Session != "" {
				ttl = int64(botIdle / time.Second)
			}
			created := req.CreatedNS
			if created == 0 {
				created = req.Created * int64(time.Second)
			}
			if age := time.Now().Unix() - req.Created; created >= cutoff && age >= 0 && age <= ttl {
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
				line := strings.ToUpper(body[:1]) + body[1:] + ": " + epmText(reply.Text)
				ok, err := s.private(req.Who, line, false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				c := &s.conversation
				if c.who == req.Who && req.Session != "" && req.Session == c.session && time.Since(c.last) < botIdle {
					c.remember(line)
					c.last = time.Now()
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
