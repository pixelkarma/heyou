package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/admin/heyou/internal/agent"
	"github.com/admin/heyou/internal/session"
)

const defaultClaudeBaseURL = "https://api.anthropic.com/v1"

type ClaudeClient struct{}

type claudeRequest struct {
	Model     string          `json:"model"`
	System    string          `json:"system,omitempty"`
	MaxTokens int             `json:"max_tokens"`
	Messages  []claudeMessage `json:"messages"`
}

type claudeMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type claudeResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *ClaudeClient) Run(ctx context.Context, state *session.State, def agent.Definition, req Request) (Response, error) {
	if strings.TrimSpace(def.APIKey) == "" {
		return Response{}, fmt.Errorf("agent %q is missing an API key", def.Name)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(def.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultClaudeBaseURL
	}

	system := strings.TrimSpace(joinInstructions(def.SystemPrompt, req.System))
	if req.JSONSchema != nil {
		schemaBytes, _ := json.Marshal(req.JSONSchema.Schema)
		system = strings.TrimSpace(system + "\n\nReturn valid JSON only. Match this schema exactly:\n" + string(schemaBytes))
	}

	messages := make([]claudeMessage, 0, len(state.History)+1)
	for _, item := range state.History {
		messages = append(messages, claudeMessage{Role: item.Role, Content: item.Content})
	}
	messages = append(messages, claudeMessage{Role: "user", Content: req.Prompt})

	payload := claudeRequest{
		Model:     def.Model,
		System:    system,
		MaxTokens: 4096,
		Messages:  messages,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("encode claude request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("create claude request: %w", err)
	}
	httpReq.Header.Set("x-api-key", def.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "application/json")
	httpReq.Header.Set("user-agent", "heyou/0")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("send claude request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read claude response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Response{}, fmt.Errorf("claude request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var decoded claudeResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Response{}, fmt.Errorf("decode claude response: %w", err)
	}
	if decoded.Error != nil && decoded.Error.Message != "" {
		return Response{}, fmt.Errorf("claude error: %s", decoded.Error.Message)
	}

	var parts []string
	for _, content := range decoded.Content {
		if content.Type == "text" && strings.TrimSpace(content.Text) != "" {
			parts = append(parts, content.Text)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	state.History = append(state.History,
		session.Turn{Role: "user", Content: req.Prompt},
		session.Turn{Role: "assistant", Content: text},
	)
	return Response{Text: text}, nil
}
