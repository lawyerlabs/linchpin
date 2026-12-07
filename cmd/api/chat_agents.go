package main

import (
	"context"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type chatAgent struct {
	ai.Profile
	Enabled   bool `json:"enabled"`
	Available bool `json:"available"`
	// Assigned is true when an admin has assigned a provider and model to this agent.
	Assigned bool `json:"assigned"`
}

// Chat settings express workspace policy. Core serves the Workspace Guide; the other
// agents are available only when the assistant module is installed and enabled.
func (h *Handlers) chatAgents(ctx context.Context, tenantID string, settings tenant.TenantSettings, assigned map[string]bool) []chatAgent {
	configured := h.aiAgent != nil && h.chatLLM != nil
	module := false
	if _, ok := modules.Installed[aiModuleID]; ok && configured {
		access, err := h.licensing.Access(ctx, tenantID, aiModuleID)
		module = err == nil && access.Read
	}
	profiles := make([]chatAgent, 0, len(ai.Profiles))
	for _, profile := range ai.Profiles {
		available := configured
		if profile.ID != ai.WorkspaceGuide {
			available = module
		}
		enabled, set := settings.ChatAgents[profile.ID]
		profiles = append(profiles, chatAgent{Profile: profile, Enabled: !set || enabled, Available: available, Assigned: assigned[profile.ID]})
	}
	return profiles
}
