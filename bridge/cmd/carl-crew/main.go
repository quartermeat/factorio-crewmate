// carl-crew is the local owner's private mailbox to the campaign pilots.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const usage = "carl-crew ask TEXT | order TEXT | read ID | status | watch"
const ttl = 180

var idPattern = regexp.MustCompile("^[0-9a-f]{16}$")
var bodies = []string{"crew", "guard", "mate"}

type letter struct {
	ID      string   `json:"id"`
	Body    string   `json:"body"`
	Who     string   `json:"who"`
	Mode    string   `json:"mode"`
	Text    string   `json:"text"`
	Created int64    `json:"created"`
	NS      int64    `json:"created_ns"`
	Session string   `json:"session"`
	History []string `json:"history"`
}

type response struct {
	State string `json:"state"`
	ID    string `json:"id"`
	Body  string `json:"body"`
	Text  string `json:"text,omitempty"`
}

type status struct {
	Name    string   `json:"name,omitempty"`
	Step    int      `json:"step,omitempty"`
	Steps   int      `json:"steps,omitempty"`
	Elapsed int64    `json:"elapsed_ticks,omitempty"`
	At      int64    `json:"at"`
	Tick    int64    `json:"tick"`
	Plan    string   `json:"plan"`
	Doing   string   `json:"doing"`
	Error   string   `json:"error,omitempty"`
	Alerts  []string `json:"alerts"`
	Age     int64    `json:"age_seconds"`
	Stale   bool     `json:"stale"`
}

func load(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func sample(root string) (status, error) {
	var s status
	if err := load(filepath.Join(root, "status.json"), &s); err != nil {
		return s, errors.New("no Crew snapshot available")
	}
	s.Age = time.Now().Unix() - s.At
	s.Stale = s.Age < 0 || s.Age > 60
	return s, nil
}

func replies(root, id string) ([]response, error) {
	if !idPattern.MatchString(id) {
		return nil, errors.New("invalid request id")
	}
	var cutoff int64
	if err := load(filepath.Join(root, "..", ".chat-cutoff"), &cutoff); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var result []response
	for _, body := range bodies {
		base := filepath.Join(root, body, id)
		var l letter
		err := load(base+".json", &l)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || l.ID != id || l.Body != body || l.Who != "desktop" {
			return nil, errors.New("invalid request")
		}
		if age := time.Now().Unix() - l.Created; l.NS < cutoff || age > ttl || age < 0 {
			return nil, errors.New("expired request")
		}
		var reply response
		if err = load(base+".reply.json", &reply); os.IsNotExist(err) {
			reply = response{ID: id, Body: body, State: "pending"}
		} else if err != nil || reply.ID != id || reply.Body != body {
			return nil, errors.New("invalid reply")
		}
		if err == nil {
			reply.State = "answered"
		}
		result = append(result, reply)
	}
	if len(result) == 0 {
		return nil, errors.New("unknown or expired request")
	}
	return result, nil
}

// Keep a short, private conversation. Delete only our own expired mailbox files.
func recent(root string, now time.Time) ([]string, error) {
	var cutoff int64
	if err := load(filepath.Join(root, "..", ".chat-cutoff"), &cutoff); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var messages []letter
	for _, body := range bodies {
		dir := filepath.Join(root, body)
		files, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			id := strings.TrimSuffix(f.Name(), ".json")
			if !idPattern.MatchString(id) || f.Name() != id+".json" {
				continue
			}
			base := filepath.Join(dir, id)
			var l letter
			if err := load(base+".json", &l); err != nil {
				return nil, err
			}
			if l.NS < cutoff || now.Unix()-l.Created > ttl {
				for _, suffix := range []string{".json", ".claimed", ".reply.json"} {
					if err := os.Remove(base + suffix); err != nil && !os.IsNotExist(err) {
						return nil, err
					}
				}
			} else if body == "crew" {
				messages = append(messages, l)
			}
		}
	}
	if len(messages) >= 32 {
		return nil, errors.New("desktop mailbox full, try again later")
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].NS < messages[j].NS })
	history := []string{}
	for _, l := range messages {
		history = append(history, "Carl: "+l.Text)
		answers, err := replies(root, l.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range answers {
			if a.Text != "" {
				history = append(history, a.Body+": "+a.Text)
			}
		}
	}
	if len(history) > 8 {
		history = history[len(history)-8:]
	}
	return history, nil
}

func send(root, mode, text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > 420 || (mode != "ask" && mode != "order") {
		return "", errors.New("use ask or order with 1-420 characters")
	}
	dir := filepath.Join(root, "crew")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", err
	}
	now := time.Now()
	history, err := recent(root, now)
	if err != nil {
		return "", err
	}
	var nonce [8]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(nonce[:])
	l := letter{id, "crew", "desktop", mode, text, now.Unix(), now.UnixNano(), "desktop", history}
	tmp, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(l)
	closeErr := tmp.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return id, os.Rename(tmp.Name(), filepath.Join(dir, id+".json"))
}

func run(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	pilot := os.Getenv("CREWMATE_PILOT_HOME")
	if pilot == "" {
		pilot = filepath.Join(home, ".local/state/factorio-pilot")
	}
	root := filepath.Join(pilot, "desktop-chat")
	out := json.NewEncoder(os.Stdout)
	switch {
	case len(args) == 1 && (args[0] == "status" || args[0] == "watch"):
		for i := 0; i < 5; i++ {
			if i > 0 {
				time.Sleep(5 * time.Second)
			}
			s, err := sample(root)
			if err != nil {
				return err
			}
			if err = out.Encode(s); err != nil {
				return err
			}
			if args[0] == "status" {
				break
			}
		}
		return nil
	case len(args) == 2 && args[0] == "read":
		result, err := replies(root, args[1])
		if err != nil {
			return err
		}
		return out.Encode(result)
	case len(args) >= 2 && (args[0] == "ask" || args[0] == "order"):
		id, err := send(root, args[0], strings.Join(args[1:], " "))
		if err != nil {
			return err
		}
		return out.Encode(map[string]string{"queued": id, "mode": args[0]})
	}
	return errors.New(usage)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
