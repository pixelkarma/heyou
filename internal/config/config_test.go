package config

import (
	"testing"

	"github.com/admin/heyou/internal/agent"
)

func TestAddAgentSetsFirstDefaultOnly(t *testing.T) {
	cfg := &Config{}

	err := cfg.AddAgent(agent.Definition{Name: "alpha", Provider: agent.ProviderOpenAI, Model: "gpt-5"})
	if err != nil {
		t.Fatalf("add alpha: %v", err)
	}
	if cfg.DefaultAgent != "alpha" {
		t.Fatalf("expected alpha default, got %q", cfg.DefaultAgent)
	}

	err = cfg.AddAgent(agent.Definition{Name: "beta", Provider: agent.ProviderClaude, Model: "sonnet"})
	if err != nil {
		t.Fatalf("add beta: %v", err)
	}
	if cfg.DefaultAgent != "alpha" {
		t.Fatalf("expected default to remain alpha, got %q", cfg.DefaultAgent)
	}
}

func TestDeleteAgentPromotesSoleRemainingAgent(t *testing.T) {
	cfg := &Config{
		DefaultAgent: "alpha",
		Agents: []agent.Definition{
			{Name: "alpha", Provider: agent.ProviderOpenAI, Model: "gpt-5"},
			{Name: "beta", Provider: agent.ProviderClaude, Model: "sonnet"},
		},
	}

	if err := cfg.DeleteAgent("alpha"); err != nil {
		t.Fatalf("delete alpha: %v", err)
	}
	if len(cfg.Agents) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(cfg.Agents))
	}
	if cfg.DefaultAgent != "beta" {
		t.Fatalf("expected beta default, got %q", cfg.DefaultAgent)
	}
}

func TestReservedDefaultName(t *testing.T) {
	cfg := &Config{}
	if err := cfg.AddAgent(agent.Definition{Name: "default", Provider: agent.ProviderOpenAI, Model: "gpt-5"}); err == nil {
		t.Fatal("expected reserved-name error")
	}
}
