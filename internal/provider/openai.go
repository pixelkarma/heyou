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
	"github.com/google/uuid"
)

const defaultOpenAIBaseURL = "https://api.openai.com/v1"

type OpenAIClient struct{}

type openAIRequest struct {
	Model              string            `json:"model"`
	Input              string            `json:"input"`
	Instructions       string            `json:"instructions,omitempty"`
	PreviousResponseID string            `json:"previous_response_id,omitempty"`
	Metadata           map[string]string `json:"metadata,omitempty"`
	Text               *openAIText       `json:"text,omitempty"`
}

type openAIResponse struct {
	ID     string `json:"id"`
	Output []struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type openAIText struct {
	Format map[string]any `json:"format,omitempty"`
}

func (c *OpenAIClient) Run(ctx context.Context, state *session.State, def agent.Definition, req Request) (Response, error) {
	if strings.TrimSpace(def.APIKey) == "" {
		return Response{}, fmt.Errorf("agent %q is missing an API key", def.Name)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(def.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultOpenAIBaseURL
	}

	payload := openAIRequest{
		Model:        def.Model,
		Input:        req.Prompt,
		Instructions: strings.TrimSpace(joinInstructions(def.SystemPrompt, req.System)),
		Metadata: map[string]string{
			"terminal_session_id": state.ID,
			"request_id":          uuid.NewString(),
		},
	}
	if state.OpenAIPreviousResponseID != "" {
		payload.PreviousResponseID = state.OpenAIPreviousResponseID
	}
	if req.JSONSchema != nil {
		payload.Text = &openAIText{
			Format: map[string]any{
				"type":        "json_schema",
				"name":        req.JSONSchema.Name,
				"description": req.JSONSchema.Description,
				"strict":      req.JSONSchema.Strict,
				"schema":      req.JSONSchema.Schema,
			},
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("encode openai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/responses", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("create openai request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+def.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "heyou/0")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("send openai request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read openai response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Response{}, fmt.Errorf("openai request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var decoded openAIResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Response{}, fmt.Errorf("decode openai response: %w", err)
	}
	if decoded.Error != nil && decoded.Error.Message != "" {
		return Response{}, fmt.Errorf("openai error: %s", decoded.Error.Message)
	}

	state.OpenAIPreviousResponseID = decoded.ID
	return Response{Text: strings.TrimSpace(extractOutputText(decoded))}, nil
}

func extractOutputText(resp openAIResponse) string {
	var parts []string
	for _, item := range resp.Output {
		if item.Type != "message" {
			continue
		}
		for _, content := range item.Content {
			if content.Type == "output_text" && strings.TrimSpace(content.Text) != "" {
				parts = append(parts, content.Text)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func joinInstructions(parts ...string) string {
	nonEmpty := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			nonEmpty = append(nonEmpty, trimmed)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}
