package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/stretchr/testify/require"
)

func TestChatTurnErrorMessageShowsPrivacyRefusal(t *testing.T) {
	require.Equal(t, "No provider for this model meets the privacy settings; choose another model",
		chatTurnErrorMessage(fmt.Errorf("llm: %w", ai.ErrNoPrivateProvider)))
	require.Equal(t, "The assistant could not answer. Try again.", chatTurnErrorMessage(errors.New("openrouter request: status 500")))
}

// The install's own address must never reach the provider: OpenRouter publishes referers in its rankings.
func TestWorkspaceProviderCarriesNoInstallAddress(t *testing.T) {
	t.Setenv("AI_TRUSTED_PROVIDER_URL", "http://llm.internal")
	t.Setenv("PASSWORD_RESET_BASE_URL", "https://firm-host.tailnet.example/reset-password")
	p := workspaceProvider(map[string]string{"base_url": "https://openrouter.ai/api", "api_key": "synthetic"}, "vendor/model")
	require.Equal(t, ai.WorkspaceProvider{BaseURL: "https://openrouter.ai/api", APIKey: "synthetic", Model: "vendor/model",
		TrustedEndpoint: "http://llm.internal"}, p)
}
