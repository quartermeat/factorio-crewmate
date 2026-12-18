package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

type epmQueue struct {
	mu      sync.Mutex
	dir     string
	tickets []epmTicket
	launch  func(epmTicket) (string, error)
	notify  chan epmTicket
}

func openEPMQueue(dir string) (*epmQueue, error) {
	q := &epmQueue{dir: dir, notify: make(chan epmTicket, 16)}
	q.launch = func(t epmTicket) (string, error) { return t.launch(dir, "") }
	b, err := os.ReadFile(dir + "/jobs.json")
	if os.IsNotExist(err) {
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &q.tickets); err != nil {
		return nil, err
	}
	for _, t := range q.tickets {
		if !regexp.MustCompile(`^[a-f0-9]{10}$`).MatchString(t.ID) || (t.Job != "" && !bridgeID.MatchString(t.Job)) {
			return nil, errors.New("invalid EPM ticket")
		}
	}
	return q, nil
}

func (q *epmQueue) save(tickets []epmTicket) error {
	b, err := json.Marshal(tickets)
	if err != nil {
		return err
	}
	if err = os.WriteFile(q.dir+"/jobs.tmp", b, 0600); err != nil {
		return err
	}
	if err = os.Rename(q.dir+"/jobs.tmp", q.dir+"/jobs.json"); err != nil {
		return err
	}
	q.tickets = tickets
	return nil
}
func (t epmTicket) active() bool {
	return t.State == "queued" || t.State == "dispatching" || t.State == "running"
}
func (t epmTicket) text() string {
	return strings.TrimSpace(fmt.Sprintf("Ticket %s %s. %s", t.ID, t.State, t.Result))
}

func (q *epmQueue) status(who, id string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var lines []string
	for i := len(q.tickets) - 1; i >= 0 && len(lines) < 4; i-- {
		t := q.tickets[i]
		if t.Who == who && (id == "" || t.ID == id) {
			lines = append(lines, t.text())
		}
	}
	if len(lines) == 0 {
		return "No matching tickets. Use EPM, work followed by a Factorio task."
	}
	return strings.Join(lines, " ")
}

func (q *epmQueue) add(who, request string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	count := 0
	for _, t := range q.tickets {
		if t.active() {
			count++
			if t.Request == request && t.Who == who {
				return t.text()
			}
		}
	}
	if count >= 4 {
		return "Four tasks are pending. Try again later."
	}
	var nonce [5]byte
	rand.Read(nonce[:])
	t := epmTicket{ID: hex.EncodeToString(nonce[:]), Who: who, Request: request, State: "queued"}
	tickets := append(q.tickets, t)
	if len(tickets) > 32 {
		tickets = tickets[1:]
	}
	if err := q.save(tickets); err != nil {
		return "Could not save the ticket. Nothing started."
	}
	return t.text()
}

func (q *epmQueue) replace(t epmTicket) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	next := append([]epmTicket(nil), q.tickets...)
	for i, item := range next {
		if item.ID == t.ID {
			next[i] = t
			if err := q.save(next); err != nil {
				log.Print("EPM job state write failed")
				return false
			}
			return true
		}
	}
	return false
}

func (q *epmQueue) first() epmTicket {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.tickets {
		if t.active() {
			return t
		}
	}
	return epmTicket{}
}

func (q *epmQueue) advance() {
	t := q.first()
	old := t
	switch t.State {
	case "queued":
		t.State = "dispatching"
		if !q.replace(t) {
			return
		}
		id, err := q.launch(t)
		if err != nil {
			t = t.recoverJob()
		} else {
			t.State = "running"
			t.Job = id
		}
	case "dispatching":
		t = t.recoverJob()
	case "running":
		t = t.poll()
	default:
		return
	}
	if old != t && q.replace(t) {
		select {
		case q.notify <- t:
		default:
		}
	}
}
func (q *epmQueue) run() {
	for {
		q.advance()
		time.Sleep(3 * time.Second)
	}
}

var epmWork = regexp.MustCompile(`(?i)^epm, work (.+)$`)
var epmStatus = regexp.MustCompile(`(?i)^epm, status(?: ([0-9a-f]{10}))?$`)

func validTask(request string) bool {
	return len(request) >= 3 && len(request) <= 320 && strings.TrimSpace(request) == request && !strings.HasSuffix(request, "?") && !strings.HasPrefix(request, "/") && !strings.ContainsAny(request, "[]") && strings.IndexFunc(request, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) < 0
}

func nativeReady(dir string) bool {
	start, err := os.Stat(dir + "/join-start")
	if err != nil {
		return false
	}
	path := dir + "/factorio-current.log"
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(start.ModTime()) || info.Size() > 16<<20 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	local, joined := false, false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "Joining game IP ADDR:") {
			local = strings.HasSuffix(line, "({127.0.0.1:34198})")
			joined = false
		}
		if strings.Contains(line, "Info ClientMultiplayerManager.cpp:") {
			if strings.Contains(line, "changing state from(") {
				joined = local && strings.HasSuffix(line, "to(InGame)")
			}
			if strings.Contains(line, "Disconnecting multiplayer") {
				joined = false
			}
		}
	}
	return joined
}
func (s *epmSession) jobCommand(who, msg string, pid int) error {
	if pid <= 0 || pid != s.pid || !nativeReady(home()+"/.local/state/factorio-view/native") {
		_, err := s.private(who, "Use fullscreen Play to manage background tasks.", true)
		return err
	}
	current, err := s.play(false)
	if err != nil || current != pid {
		return nil
	}
	ok, err := s.private(who, "", true)
	if !ok || err != nil {
		return err
	}
	reply := "Use EPM, work followed by a short, single-line Factorio task."
	if m := epmStatus.FindStringSubmatch(msg); m != nil {
		reply = s.jobs.status(who, strings.ToLower(m[1]))
	} else if m := epmWork.FindStringSubmatch(msg); m != nil && validTask(m[1]) {
		reply = s.jobs.add(who, m[1])
	}
	_, err = s.private(who, reply, true)
	return err
}
