package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

type config struct {
	Campaign    string
	State       string
	Repo        string
	Bridge      string
	Claude      string
	Worktrees   string
	Interval    time.Duration
	StallWindow time.Duration
}

func defaults() config {
	home, _ := os.UserHomeDir()
	return config{
		Campaign: filepath.Join(home, ".local/share/crewmate-campaign"),
		State:    filepath.Join(home, ".local/state/factorio-victory-epm"),
		Repo:     filepath.Join(home, "work/factorio-crewmate"), Worktrees: filepath.Join(home, "worktrees"),
		Claude: filepath.Join(home, ".local/bin/claude"), Interval: 30 * time.Second,
		StallWindow: 15 * time.Minute,
	}
}

func main() {
	cfg := defaults()
	flag.StringVar(&cfg.Campaign, "campaign", cfg.Campaign, "private campaign directory")
	flag.StringVar(&cfg.State, "state", cfg.State, "persistent supervisor state directory")
	flag.StringVar(&cfg.Repo, "repo", cfg.Repo, "integrated crewmate repository")
	flag.StringVar(&cfg.Bridge, "bridge", "", "campaign bridge binary (default: campaign/crewmate)")
	flag.StringVar(&cfg.Worktrees, "worktrees", cfg.Worktrees, "parent directory for worker worktrees")
	flag.StringVar(&cfg.Claude, "claude", cfg.Claude, "Claude CLI")
	flag.DurationVar(&cfg.Interval, "interval", cfg.Interval, "observation interval")
	flag.DurationVar(&cfg.StallWindow, "stall-window", cfg.StallWindow, "wall-clock time without progress before declaring a stall")
	flag.Parse()
	if flag.NArg() != 0 || cfg.Interval < time.Second || cfg.StallWindow <= 0 {
		log.Fatal("usage: factorio-victory-epm [-campaign DIR] [-state DIR] [-repo DIR] [-bridge FILE] [-claude FILE] [-interval DURATION] [-stall-window DURATION]")
	}
	if cfg.Bridge == "" {
		cfg.Bridge = filepath.Join(cfg.Campaign, "crewmate")
	}
	if err := os.MkdirAll(cfg.State, 0700); err != nil {
		log.Fatal(err)
	}
	lock, err := lockState(filepath.Join(cfg.State, "supervisor.lock"))
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	s := &supervisor{cfg: cfg, game: &bridgeClient{cfg: cfg}, model: &claudeClient{binary: cfg.Claude, scratch: cfg.State}, workers: &bridgeWorkers{cfg: cfg}, now: time.Now}
	if err := s.load(); err != nil {
		log.Fatal(err)
	}
	log.Printf("supervising Factorio campaign at %s", cfg.Campaign)
	for {
		if err := s.step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("cycle: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(cfg.Interval):
		}
	}
}

func lockState(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another supervisor holds %s: %w", path, err)
	}
	return f, nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".status-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
