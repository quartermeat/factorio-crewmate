package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultSessionsKeepPreviousWorlds(t *testing.T) {
	dir := t.TempDir()
	first, generate, err := sessionWorld(dir, "", false)
	if err != nil || !generate {
		t.Fatalf("default must generate a world: %q %v %v", first, generate, err)
	}
	if err := os.WriteFile(first, []byte("previous progress"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, generate, err := sessionWorld(dir, "", false)
	if err != nil || !generate || second == first {
		t.Fatalf("next session must get an unused world: %q %v %v", second, generate, err)
	}
	if filepath.Dir(filepath.Dir(second)) != filepath.Join(dir, "sessions") {
		t.Fatalf("world outside the session directory: %s", second)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Fatalf("new session must not reuse an existing save: %v", err)
	}
	contents, err := os.ReadFile(first)
	if err != nil || string(contents) != "previous progress" {
		t.Fatalf("previous world changed: %q %v", contents, err)
	}
}

func TestExplicitSaveResumesUnlessFreshIsRequested(t *testing.T) {
	dir := t.TempDir()
	requested := filepath.Join(dir, "existing.zip")
	for _, fresh := range []bool{false, true} {
		world, generate, err := sessionWorld(dir, requested, fresh)
		if err != nil || world != requested || generate != fresh {
			t.Fatalf("explicit save with fresh=%v: %q %v %v", fresh, world, generate, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions")); !os.IsNotExist(err) {
		t.Fatalf("explicit saves must not allocate session directories: %v", err)
	}
}
