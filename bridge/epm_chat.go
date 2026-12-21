package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var epmExit = regexp.MustCompile(`(?i)^epm,? exit game\.?$`)

type epmLine struct {
	Seq, Tick uint64
	Who       *string
	Message   string
	Handled   bool
	Direct    bool
	Bot       string
}
type epmFeed struct {
	Sequence, Tick uint64
	Heard          []epmLine
}
type epmExchange struct {
	At    time.Time
	Chat  []string
	Reply string
}
type epmSession struct {
	botDir       string
	conversation botConversation
	link         *epmLink
	jobs         *epmQueue
	game         *Game
	dir          string
	play         func(bool) (int, error)
	last         epmFeed
	ready        bool
	pid          int
	history      []epmExchange
	pending      []string
	who          string
	busy         chan string
}

func runEPMChat() error {
	dir := filepath.Join(home(), ".local/state/factorio-epm-chat")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return err
	}
	jobs, err := openEPMQueue(dir)
	if err != nil {
		return err
	}
	link, err := loadLink()
	if err != nil {
		return err
	}
	go jobs.run()
	for {
		pass, err := os.ReadFile(filepath.Join(home(), ".local/share/crewmate-campaign/rcon-password"))
		if err != nil {
			return err
		}
		client, err := Dial(*address, strings.TrimSpace(string(pass)), 3*time.Second)
		if err == nil {
			s := epmSession{botDir: botDirectory(), link: link, jobs: jobs, game: &Game{client: client}, dir: dir, play: epmPlay}
			log.Print("EPM connected, skipping backlog")
			for s.step() == nil {
				time.Sleep(700 * time.Millisecond)
			}
			client.Close()
		}
		log.Print("EPM disconnected, retrying")
		time.Sleep(3 * time.Second)
	}
}

func epmPlay(exit bool) (int, error) {
	action := "status"
	if exit {
		action = "spectate"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, filepath.Join(home(), ".local/state/factorio-pilot/bin/factorio-play"), action).Output()
	if err != nil || exit {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(output)))
}

// Validate membership and alias again in the same tick as the private print.
// chat_after supplies names only. Require an unambiguous slot for blank chat.
const epmGuard = `/sc local p=game.get_player("quartermeat") if not p and game.surfaces.nauvis.map_gen_settings.seed==1816403792 then local first=game.get_player(1) if first and first.name=="" and #game.connected_players==1 then p=first for _,other in pairs(game.players) do if other.index~=1 and other.name=="" then p=nil end end end end local c=helpers.json_to_table(remote.call("crewmate","camera_status",{player="quartermeat"})) if p and p.connected and c.ok and c.result.connected and c.result.player=="quartermeat" and `

func epmLiteral(text string) string {
	var b strings.Builder
	for _, v := range []byte(text) {
		fmt.Fprintf(&b, "\\%03d", v)
	}
	return "'" + b.String() + "'"
}

func (s *epmSession) private(who, msg string, sole bool) (bool, error) {
	if who != "" && who != "quartermeat" {
		return false, nil
	}
	cmd := epmGuard + "p.name==" + epmLiteral(who)
	if sole {
		cmd += " and #game.connected_players==1"
	}
	cmd += " then "
	if msg != "" {
		cmd += "p.print(" + epmLiteral("[Factorio bridge] "+msg) + ") "
	}
	raw, err := s.game.client.Exec(cmd + `rcon.print("yes") else rcon.print("no") end`)
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(raw) {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	}
	return false, errors.New("owner check unavailable")
}

func epmText(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '[' || r == ']' {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 420 {
		for i := range text {
			if i >= 416 {
				return text[:i] + "…"
			}
		}
	}
	return text
}

func (s *epmSession) exit(who string, pid int) error {
	if pid <= 0 || pid != s.pid {
		_, err := s.private(who, "I couldn't verify a managed Play session. Leaving the game open.", false)
		return err
	}
	ok, err := s.private(who, "Returning to the viewer.", true)
	if err != nil || !ok {
		return err
	}
	if current, err := s.play(false); err == nil && current == pid {
		if ok, err := s.private(who, "", true); !ok || err != nil {
			return err
		}
		if _, err = s.play(true); err == nil {
			s.ready = false
			return nil
		}
	}
	_, err = s.private(who, "Couldn't confirm the switch back to the viewer.", false)
	return err
}

func (s *epmSession) step() error {
	pid, err := s.play(false)
	if err != nil {
		pid = 0
	}
	raw, err := s.game.Call("epm_chat_after", epmMap{"sequence": s.last.Sequence})
	if err != nil {
		return err
	}
	var f epmFeed
	if err = json.Unmarshal(raw, &f); err != nil {
		return err
	}
	prev := s.last
	s.last = epmFeed{Sequence: f.Sequence, Tick: f.Tick}
	rollback := f.Sequence < prev.Sequence || f.Tick < prev.Tick
	if rollback && s.botDir != "" {
		if err := markBotRollback(s.botDir); err != nil {
			return err
		}
	}
	if !s.ready || rollback || s.pid != pid {
		s.conversation = botConversation{}
		s.ready = true
		s.pid = pid
		s.history = nil
		s.pending = nil
		s.busy = nil
		s.who = ""
		return nil
	}
	if s.jobs != nil && pid > 0 {
		select {
		case ticket := <-s.jobs.notify:
			if _, err := s.private(ticket.Who, ticket.text(), true); err != nil {
				return err
			}
		default:
		}
	}
	if s.link != nil {
		if err := s.deliver(); err != nil {
			return err
		}
	}
	if s.botDir != "" && pid > 0 {
		if err := s.botReplies(); err != nil {
			return err
		}
	}
	verified := make(map[string]bool)
	for _, line := range f.Heard {
		if line.Seq <= prev.Sequence || line.Seq > f.Sequence || line.Tick < prev.Tick || line.Tick > f.Tick || f.Tick-line.Tick > 300 || line.Who == nil || line.Handled {
			continue
		}
		prev.Sequence = line.Seq
		who := *line.Who
		msg := strings.TrimSpace(line.Message)
		if (who != "" && who != "quartermeat") || msg == "" || (!line.Direct && strings.HasPrefix(msg, "/")) {
			continue
		}
		if line.Bot != "" {
			if pid > 0 && !line.Direct {
				if err := s.botCommand(who, line.Bot, msg); err != nil {
					return err
				}
			}
			continue
		}
		if !line.Direct && epmExit.MatchString(msg) {
			return s.exit(who, pid)
		}
		if !line.Direct && s.jobs != nil && (epmStatus.MatchString(msg) || epmWork.MatchString(msg)) {
			if err := s.jobCommand(who, msg, pid); err != nil {
				return err
			}
			continue
		}
		if m := epmAddress.FindStringSubmatch(msg); m != nil || line.Direct {
			if !line.Direct {
				msg = m[1]
			}
			ok, err := s.private(who, "", false)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if s.link == nil {
				_, err = s.private(who, "No coordinator thread is linked.", false)
				if err != nil {
					return err
				}
				continue
			}
			id, err := s.link.receive(who, msg)
			if err != nil {
				return err
			}
			go s.link.notify(id)
			if _, err = s.private(who, "Queued for coordinator #"+id+".", false); err != nil {
				return err
			}
			continue
		}
		// The managed owner talks directly to the pilots. Coordinator
		// commands above and the unmanaged chat assistant stay separate.
		if pid > 0 && s.botDir != "" {
			if err := s.botCommand(who, "", msg); err != nil {
				return err
			}
			continue
		}
		if len(s.pending) > 0 && s.who != who {
			continue
		}
		if _, checked := verified[who]; !checked {
			ack := ""
			if len(s.pending) == 0 {
				ack = "Game chat assistant heard you."
			}
			ok, err := s.private(who, ack, false)
			if err != nil {
				return err
			}
			verified[who] = ok
		}
		if !verified[who] {
			continue
		}
		if s.who != who {
			s.busy = nil
			s.history = nil
			s.who = who
		}
		s.pending = append(s.pending, epmText(msg))
		if len(s.pending) > 5 {
			s.pending = s.pending[1:]
		}
	}
	select {
	case answer := <-s.busy:
		s.busy = nil
		ok, err := s.private(s.who, "Game chat assistant: "+answer, false)
		if err != nil {
			return err
		}
		if !ok {
			s.pending = nil
			s.history = nil
			return nil
		}
		s.history[len(s.history)-1].Reply = answer
		if err = s.save(); err != nil {
			return err
		}
	default:
	}
	if s.busy == nil && len(s.pending) > 0 {
		return s.start()
	}
	return nil
}

func (s *epmSession) save() error {
	data, err := json.Marshal(s.history)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dir, ".chat-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(s.dir, "latest.json"))
}

func (s *epmSession) start() error {
	s.history = append(s.history, epmExchange{At: time.Now().UTC(), Chat: s.pending})
	if len(s.history) > 4 {
		s.history = s.history[1:]
	}
	s.pending = nil
	if err := s.save(); err != nil {
		return err
	}
	// Project only structured fields, never pilot logs, messages or inventories.
	snapshot := epmMap{"Conversation": s.history}
	for _, body := range []string{"crew", "mate", "guard", "brute"} {
		raw, err := s.game.Call("status", epmMap{"body": body})
		var status struct {
			Body struct {
				Missing, Walking bool
				Health           float64
				Position         struct{ X, Y float64 }
				Doing            string
			}
			Research *struct {
				Name     string
				Progress float64
				Queued   int
			}
		}
		if err == nil && json.Unmarshal(raw, &status) == nil {
			if strings.HasPrefix(status.Body.Doing, "following ") {
				status.Body.Doing = "following player"
			}
			snapshot[body] = status.Body
			snapshot["Research"] = status.Research
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	s.busy = make(chan string, 1)
	go func(result chan string) {
		reply, err := epmAnswer(string(data))
		reply = epmText(reply)
		if err != nil || reply == "" {
			log.Print("EPM answer unavailable")
			reply = "I heard you, but Codex couldn't answer just now."
		}
		result <- reply
	}(s.busy)
	return nil
}
