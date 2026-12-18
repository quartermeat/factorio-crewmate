package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var threadID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var receiptID = regexp.MustCompile("^[0-9a-f]{16}$")
var epmAddress = regexp.MustCompile("(?i)^epm(?:,|:)? +(.+)$")

type epmLink struct{ dir, thread string }
type epmLetter struct {
	ID, Thread, Owner, Message string
	At                         time.Time
}

func loadLink() (*epmLink, error) {
	data, err := os.ReadFile(filepath.Join(home(), ".config/crewmate/epm-thread"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	thread := strings.TrimSpace(string(data))
	if !threadID.MatchString(thread) {
		return nil, errors.New("invalid epm-thread")
	}
	dir := filepath.Join(home(), ".local/state/factorio-epm-chat/linked", thread)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &epmLink{dir, thread}, nil
}

// Publish complete records without replacing a concurrent reply.
func (l *epmLink) publish(name string, data []byte) error {
	f, err := os.CreateTemp(l.dir, ".writing-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Link(f.Name(), filepath.Join(l.dir, name))
}

func (l *epmLink) receive(who, msg string) (string, error) {
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(token[:])
	data, err := json.Marshal(epmLetter{id, l.thread, who, msg, time.Now().UTC()})
	if err != nil {
		return "", err
	}
	return id, l.publish(id+".request", data)
}

func (l *epmLink) notify(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bin, err := os.Executable()
	if err != nil {
		return
	}
	notice := fmt.Sprintf("Authenticated owner Factorio chat receipt %s. Read the JSON with %q epm-read %s, then answer the owner privately with %q epm-reply %s 'your answer'.", id, bin, id, bin, id)
	if err := epmWake(ctx, epmSocket(), l.thread, notice); err == nil {
		return
	} else {
		log.Printf("owner receipt %s live notification unavailable: %v", id, err)
	}
	queueCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if err := exec.CommandContext(queueCtx, "/usr/local/bin/codex", "queue", "--thread", l.thread, "--message", notice).Run(); err != nil {
		log.Printf("owner receipt %s awaiting pickup; queue notification unavailable", id)
	}
}

func (l *epmLink) read(id string) (epmLetter, error) {
	var letter epmLetter
	if !receiptID.MatchString(id) {
		return letter, errors.New("invalid receipt")
	}
	raw, err := os.ReadFile(filepath.Join(l.dir, id+".request"))
	if err != nil {
		return letter, err
	}
	err = json.Unmarshal(raw, &letter)
	if err == nil && (letter.ID != id || letter.Thread != l.thread || (letter.Owner != "" && letter.Owner != "quartermeat")) {
		err = errors.New("receipt identity mismatch")
	}
	return letter, err
}
func epmLinkedCLI(command string, args []string) error {
	l, err := loadLink()
	if err != nil {
		return err
	}
	if l == nil || os.Getenv("CODEX_THREAD_ID") != l.thread {
		return errors.New("requires configured coordinator thread")
	}
	if command == "epm-inbox" {
		files, err := filepath.Glob(filepath.Join(l.dir, "*.request"))
		if err != nil {
			return err
		}
		ids := []string{}
		for _, file := range files {
			id := strings.TrimSuffix(filepath.Base(file), ".request")
			if _, err := os.Stat(filepath.Join(l.dir, id+".answered")); os.IsNotExist(err) {
				ids = append(ids, id)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(ids)
	}
	if len(args) < 1 {
		return errors.New("receipt required")
	}
	letter, err := l.read(args[0])
	if err != nil {
		return err
	}
	if command == "epm-read" {
		return json.NewEncoder(os.Stdout).Encode(letter)
	}
	if len(args) != 2 || epmText(args[1]) == "" {
		return errors.New("supply receipt and reply")
	}
	return l.publish(letter.ID+".answered", []byte(epmText(args[1])))
}

func (s *epmSession) deliver() error {
	files, err := filepath.Glob(filepath.Join(s.link.dir, "*.answered"))
	if err != nil {
		return err
	}
	for _, file := range files {
		id := strings.TrimSuffix(filepath.Base(file), ".answered")
		if _, err := os.Stat(file + ".sent"); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		letter, err := s.link.read(id)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		ok, err := s.private(letter.Owner, "Coordinator #"+id+": "+string(data), false)
		if err != nil {
			return err
		}
		if ok {
			return s.link.publish(id+".answered.sent", nil)
		}
	}
	return nil
}
