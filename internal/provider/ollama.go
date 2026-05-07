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

const defaultOllamaBaseURL = "http://localhost:11434/api"

type OllamaClient struct{}

type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Format   any             `json:"format,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaResponse struct {
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
	Error string `json:"error,omitempty"`
}

func (c *OllamaClient) Run(ctx context.Context, state *session.State, def agent.Definition, req Request) (Response, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(def.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultOllamaBaseURL
	}

	messages := make([]ollamaMessage, 0, len(state.History)+2)
	system := strings.TrimSpace(joinInstructions(def.SystemPrompt, req.System))
	if req.JSONSchema != nil {
		schemaBytes, _ := json.Marshal(req.JSONSchema.Schema)
		system = strings.TrimSpace(system + "\n\nReturn valid JSON only. Match this schema exactly.")
		messages = append(messages, ollamaMessage{Role: "system", Content: system})
		_ = schemaBytes
	} else if system != "" {
		messages = append(messages, ollamaMessage{Role: "system", Content: system})
	}

	for _, item := range state.History {
		messages = append(messages, ollamaMessage{Role: item.Role, Content: item.Content})
	}
	messages = append(messages, ollamaMessage{Role: "user", Content: req.Prompt})

	payload := ollamaRequest{
		Model:    def.Model,
		Messages: messages,
		Stream:   false,
	}
	if req.JSONSchema != nil {
		payload.Format = req.JSONSchema.Schema
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("encode ollama request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("create ollama request: %w", err)
	}
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("accept", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("send ollama request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read ollama response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Response{}, fmt.Errorf("ollama request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var decoded ollamaResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Response{}, fmt.Errorf("decode ollama response: %w", err)
	}
	if decoded.Error != "" {
		return Response{}, fmt.Errorf("ollama error: %s", decoded.Error)
	}

	text := strings.TrimSpace(decoded.Message.Content)
	state.History = append(state.History,
		session.Turn{Role: "user", Content: req.Prompt},
		session.Turn{Role: "assistant", Content: text},
	)
	return Response{Text: text}, nil
}
