package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const expiryWindow = 12 * time.Hour

var (
	tempDir = os.TempDir
	getenv  = os.Getenv
)

type State struct {
	ID                       string    `json:"id"`
	CurrentAgent             string    `json:"current_agent,omitempty"`
	InitialDefault           string    `json:"initial_default_agent,omitempty"`
	LastMode                 string    `json:"last_mode,omitempty"`
	OpenAIPreviousResponseID string    `json:"openai_previous_response_id,omitempty"`
	History                  []Turn    `json:"history,omitempty"`
	CreatedAt                time.Time `json:"created_at"`
	LastActiveAt             time.Time `json:"last_active_at"`
	LastPrompt               string    `json:"last_prompt,omitempty"`
	LastWorkingDir           string    `json:"last_working_dir,omitempty"`
}

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func Root() string {
	return filepath.Join(tempDir(), "heyou-sessions")
}

func DeriveID() (string, error) {
	if env := strings.TrimSpace(getenv("HEYOU_SESSION_ID")); env != "" {
		return env, nil
	}

	parts := []string{
		"tty=" + readLinkBestEffort("/dev/fd/0"),
		"ppid=" + fmt.Sprint(os.Getppid()),
		"term_session_id=" + getenv("TERM_SESSION_ID"),
		"kitty_pid=" + getenv("KITTY_PID"),
		"tmux_pane=" + getenv("TMUX_PANE"),
		"sty=" + getenv("STY"),
		"wezterm=" + getenv("WEZTERM_PANE"),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16]), nil
}

func LoadOrCreate(defaultAgent string) (*State, error) {
	if err := gc(); err != nil {
		return nil, err
	}

	id, err := DeriveID()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(Root(), id+".json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		now := time.Now().UTC()
		return &State{
				ID:             id,
				CurrentAgent:   defaultAgent,
				InitialDefault: defaultAgent,
				LastMode:       "print",
				CreatedAt:      now,
				LastActiveAt:   now,
			}, Save(&State{
				ID:             id,
				CurrentAgent:   defaultAgent,
				InitialDefault: defaultAgent,
				LastMode:       "print",
				CreatedAt:      now,
				LastActiveAt:   now,
			})
	}
	if err != nil {
		return nil, fmt.Errorf("read session: %w", err)
	}

	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parse session: %w", err)
	}

	if state.CurrentAgent == "" {
		state.CurrentAgent = defaultAgent
	}
	if state.InitialDefault == "" {
		state.InitialDefault = defaultAgent
	}
	state.LastActiveAt = time.Now().UTC()
	return &state, Save(&state)
}

func Save(state *State) error {
	if err := os.MkdirAll(Root(), 0o755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	state.LastActiveAt = time.Now().UTC()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	data = append(data, '\n')
	path := filepath.Join(Root(), state.ID+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write session: %w", err)
	}
	return nil
}

func readLinkBestEffort(path string) string {
	target, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	return target
}

func gc() error {
	entries, err := os.ReadDir(Root())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read session dir: %w", err)
	}

	cutoff := time.Now().Add(-expiryWindow)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(Root(), entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
		}
	}
	return nil
}
