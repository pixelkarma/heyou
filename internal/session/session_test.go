package session

import (
	"path/filepath"
	"testing"
)

func TestLoadOrCreateUsesDefaultAgentSnapshot(t *testing.T) {
	tmp := t.TempDir()
	oldTempDir := tempDir
	oldGetenv := getenv
	t.Cleanup(func() {
		tempDir = oldTempDir
		getenv = oldGetenv
	})
	tempDir = func() string { return tmp }
	getenv = func(key string) string {
		if key == "HEYOU_SESSION_ID" {
			return "session-a"
		}
		return ""
	}

	state, err := LoadOrCreate("alpha")
	if err != nil {
		t.Fatalf("load/create: %v", err)
	}
	if state.CurrentAgent != "alpha" {
		t.Fatalf("expected current alpha, got %q", state.CurrentAgent)
	}
	if state.InitialDefault != "alpha" {
		t.Fatalf("expected initial default alpha, got %q", state.InitialDefault)
	}

	state.CurrentAgent = "beta"
	if err := Save(state); err != nil {
		t.Fatalf("save: %v", err)
	}

	reloaded, err := LoadOrCreate("gamma")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.CurrentAgent != "beta" {
		t.Fatalf("expected existing current agent beta, got %q", reloaded.CurrentAgent)
	}
	if reloaded.InitialDefault != "alpha" {
		t.Fatalf("expected initial default snapshot alpha, got %q", reloaded.InitialDefault)
	}
}

func TestRootUsesTempDir(t *testing.T) {
	tmp := t.TempDir()
	oldTempDir := tempDir
	t.Cleanup(func() { tempDir = oldTempDir })
	tempDir = func() string { return tmp }

	want := filepath.Join(tmp, "heyou-sessions")
	if got := Root(); got != want {
		t.Fatalf("expected root %q, got %q", want, got)
	}
}
