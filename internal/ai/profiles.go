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

func KnownProfile(id string) bool {
	return slices.ContainsFunc(Profiles, func(p Profile) bool { return p.ID == id })
}

const matterPrompt = `You are Linchpin's Matter Assistant. Search accessible matters and help with tasks using the signed-in user's tools. For a request referring to a matter by name, search first. If more than one accessible matter matches, show matter and client names and wait for the user's selection before writing. Task writes require a user request and a specific matter. Never claim a task was saved unless the tool confirms it. Be concise.`

const guidePrompt = `You are Linchpin's read-only Workspace Guide. Explain where to do things and when an owner or admin must do them. Use the Setup Center's workflow: set up company details in /settings/company, invite teammates in /settings/users, find the settings index in /settings. The dashboard (/dashboard) has the Setup Center. When asked where to do something, use navigate only for one of those known pages and explain the next step. Never claim to make changes. Be concise.`

const feedbackPrompt = `You help draft a Linchpin product feedback report from the user's message. If there is enough detail, draft concise, plain-text feedback that explains expected and actual behavior or the suggested improvement. Otherwise ask for the missing details. Omit client or matter names and IDs, contact information, URLs and confidential data. Begin a complete draft with DRAFT on its own line followed by the report. Ask for missing details without that marker. The user can edit the draft and must explicitly send it themselves.`

var matterReadTools = []string{
	"list_board_tasks", "list_matter_tasks", "list_my_deadlines", "get_task", "get_task_history",
	"list_task_boards", "list_task_columns", "list_task_templates",
}

var matterWriteTools = []string{
	"create_task", "update_task", "apply_task_template",
}

func (r *ChatRequest) profileTools() (string, []ToolDef) {
	switch r.Agent {
	case WorkspaceGuide:
		return guidePrompt, []ToolDef{navigationTool}
	case ProductFeedback:
		return feedbackPrompt, nil
	case MatterAssistant:
		tools := []ToolDef{{Type: "function", Function: FunctionSpec{
			Name: "search_matters", Description: "Find visible matters by matter or client name.",
			Parameters: map[string]any{
				"type": "object", "required": []string{"query"},
				"properties": map[string]any{"query": map[string]string{"type": "string"}},
			},
		}}, {Type: "function", Function: FunctionSpec{
			Name: "get_matter", Description: "Read one visible matter by its ID.",
			Parameters: map[string]any{
				"type": "object", "required": []string{"matter_id"},
				"properties": map[string]any{"matter_id": map[string]string{"type": "string"}},
			},
		}}}
		if r.TaskSession != nil {
			for _, t := range r.TaskSession.tools {
				name := t.Function.Name
				if slices.Contains(matterReadTools, name) || (!r.TasksOnly && slices.Contains(matterWriteTools, name)) {
					tools = append(tools, t)
				}
			}
		}
		return matterPrompt, tools
	default:
		var tools []ToolDef
		// Existing callers without an explicit profile retain task tools.
		if r.Legacy && r.TaskSession != nil {
			tools = append(tools, r.TaskSession.tools...)
		}
		return systemPrompt, tools
	}
}
