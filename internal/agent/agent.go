package agent

import "fmt"

const (
	ProviderOpenAI  = "openai"
	ProviderClaude  = "claude"
	ProviderOllama  = "ollama"
	DefaultMode     = "print"
	ModePrint       = "print"
	ModeAuto        = "auto"
	ModeFull        = "full"
	DefaultProvider = ProviderOpenAI
)

var validProviders = map[string]struct{}{
	ProviderOpenAI: {},
	ProviderClaude: {},
	ProviderOllama: {},
}

var validModes = map[string]struct{}{
	ModePrint: {},
	ModeAuto:  {},
	ModeFull:  {},
}

type Definition struct {
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	APIKey       string `json:"api_key"`
	SystemPrompt string `json:"system_prompt,omitempty"`
	HelperModel  string `json:"helper_model,omitempty"`
	BaseURL      string `json:"base_url,omitempty"`
}

func ValidateProvider(provider string) error {
	if _, ok := validProviders[provider]; !ok {
		return fmt.Errorf("unsupported provider %q", provider)
	}
	return nil
}

func ValidateMode(mode string) error {
	if _, ok := validModes[mode]; !ok {
		return fmt.Errorf("unsupported mode %q", mode)
	}
	return nil
}
