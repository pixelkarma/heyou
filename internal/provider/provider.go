package provider

import (
	"context"
	"fmt"

	"github.com/admin/heyou/internal/agent"
	"github.com/admin/heyou/internal/session"
)

type Request struct {
	Prompt     string
	System     string
	JSONSchema *JSONSchema
}

type Response struct {
	Text string
}

type JSONSchema struct {
	Name        string
	Description string
	Schema      map[string]any
	Strict      bool
}

type Client interface {
	Run(context.Context, *session.State, agent.Definition, Request) (Response, error)
}

func New(def agent.Definition) (Client, error) {
	switch def.Provider {
	case agent.ProviderOpenAI:
		return &OpenAIClient{}, nil
	case agent.ProviderClaude:
		return &ClaudeClient{}, nil
	case agent.ProviderOllama:
		return &OllamaClient{}, nil
	default:
		return nil, fmt.Errorf("unsupported provider %q", def.Provider)
	}
}
