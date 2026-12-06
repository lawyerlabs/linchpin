package ai

var navigationTool = ToolDef{Type: "function", Function: FunctionSpec{
	Name: "navigate", Description: "Tell the frontend to navigate to a page. Use when the user asks to go somewhere, or after creating/finding a record so they can see it.",
	Parameters: map[string]any{
		"type": "object", "required": []string{"path", "label"},
		"properties": map[string]any{
			"path":  map[string]string{"type": "string", "description": "Frontend route, e.g. /matters or /tasks"},
			"label": map[string]string{"type": "string", "description": "Human-readable description of the destination"},
		},
	},
}}
