package ai

import "slices"

const (
	MatterAssistant = "matter"
	WorkspaceGuide  = "guide"
	ProductFeedback = "feedback"
)

type Profile struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Starters    []string `json:"starters"`
}

var Profiles = []Profile{
	{MatterAssistant, "Matter Assistant", "Find matters, review deadlines, and coordinate work.", []string{"What needs my review?", "Find the lease matter", "Show upcoming task deadlines"}},
	{WorkspaceGuide, "Workspace Guide", "Find your way around Linchpin and get help with workspace settings.", []string{"Where do I update company details?", "How do I invite a team member?", "Where can I find workspace settings?"}},
	{ProductFeedback, "Product Feedback", "Turn a rough idea or a problem into feedback you can review before sharing.", []string{"Describe a problem I ran into", "Suggest an improvement", "What makes a useful bug report?"}},
}

// Profiles lists every chat agent a workspace can toggle. Core serves only the Workspace
// Guide; the assistant module serves the others.
func KnownProfile(id string) bool {
	return slices.ContainsFunc(Profiles, func(p Profile) bool { return p.ID == id })
}

const guidePrompt = `You are Linchpin's read-only Workspace Guide. Explain where to do things and when an owner or admin must do them. Use the Setup Center's workflow: set up company details in /settings/company, invite teammates in /settings/users, find the settings index in /settings. The dashboard (/dashboard) has the Setup Center. When asked where to do something, use navigate only for one of those known pages and explain the next step. Never claim to make changes. Be concise.`
