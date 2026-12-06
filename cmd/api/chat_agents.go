package main

import (
	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type chatAgent struct {
	ai.Profile
	Enabled   bool `json:"enabled"`
	Available bool `json:"available"`
	// Assigned is true when an admin has assigned a provider and model to this agent.
	Assigned bool `json:"assigned"`
}

// Chat settings express workspace policy. Availability also depends on the
// installation and the signed-in actor, and is enforced again for each turn.
func (h *Handlers) chatAgents(settings tenant.TenantSettings, role string, assigned map[string]bool) []chatAgent {
	profiles := make([]chatAgent, 0, len(ai.Profiles))
	for _, profile := range ai.Profiles {
		available := h.aiAgent != nil && h.chatLLM != nil
		switch profile.ID {
		case ai.MatterAssistant:
			available = available && h.chatTaskPort != ""
		case ai.ProductFeedback:
			available = available && h.feedbackAvailable()
		}
		enabled, set := settings.ChatAgents[profile.ID]
		profiles = append(profiles, chatAgent{Profile: profile, Enabled: !set || enabled, Available: available, Assigned: assigned[profile.ID]})
	}
	return profiles
}
