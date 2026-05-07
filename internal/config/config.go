package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/admin/heyou/internal/agent"
)

var userConfigDir = os.UserConfigDir

type Config struct {
	DefaultAgent string             `json:"default_agent,omitempty"`
	Agents       []agent.Definition `json:"agents"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

func Path() (string, error) {
	root, err := userConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(root, "heyou", "config.json"), nil
}

func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{Agents: []agent.Definition{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Agents == nil {
		cfg.Agents = []agent.Definition{}
	}
	return &cfg, nil
}

func Save(cfg *Config) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	cfg.UpdatedAt = time.Now().UTC()

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func (c *Config) Agent(name string) (*agent.Definition, bool) {
	for i := range c.Agents {
		if c.Agents[i].Name == name {
			return &c.Agents[i], true
		}
	}
	return nil, false
}

func (c *Config) AddAgent(def agent.Definition) error {
	if def.Name == "" {
		return errors.New("agent name is required")
	}
	if def.Name == "default" {
		return errors.New(`agent name "default" is reserved`)
	}
	if _, exists := c.Agent(def.Name); exists {
		return fmt.Errorf("agent %q already exists", def.Name)
	}
	if err := agent.ValidateProvider(def.Provider); err != nil {
		return err
	}
	c.Agents = append(c.Agents, def)
	if len(c.Agents) == 1 {
		c.DefaultAgent = def.Name
	}
	return nil
}

func (c *Config) DeleteAgent(name string) error {
	index := slices.IndexFunc(c.Agents, func(def agent.Definition) bool {
		return def.Name == name
	})
	if index == -1 {
		return fmt.Errorf("agent %q not found", name)
	}

	c.Agents = append(c.Agents[:index], c.Agents[index+1:]...)

	switch len(c.Agents) {
	case 0:
		c.DefaultAgent = ""
	case 1:
		c.DefaultAgent = c.Agents[0].Name
	case 2, 3, 4, 5:
		if c.DefaultAgent == name {
			c.DefaultAgent = c.Agents[0].Name
		}
	default:
		if c.DefaultAgent == name {
			c.DefaultAgent = c.Agents[0].Name
		}
	}

	return nil
}

func (c *Config) SetDefaultAgent(name string) error {
	if _, exists := c.Agent(name); !exists {
		return fmt.Errorf("agent %q not found", name)
	}
	c.DefaultAgent = name
	return nil
}

func (c *Config) UpdateAgent(name string, update func(*agent.Definition) error) error {
	def, exists := c.Agent(name)
	if !exists {
		return fmt.Errorf("agent %q not found", name)
	}
	if err := update(def); err != nil {
		return err
	}
	if def.Name == "default" {
		return errors.New(`agent name "default" is reserved`)
	}
	if err := agent.ValidateProvider(def.Provider); err != nil {
		return err
	}
	return nil
}
