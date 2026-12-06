package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

func (a *cliApp) runAgent(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("agent subcommand required")
	}
	switch args[0] {
	case "run":
		return a.runAgentRunner(ctx, args[1:])
	case "list":
		return a.runWorkflowRequest(ctx, args, http.MethodGet, "agent-members")
	case "create":
		return a.runWorkflowRequest(ctx, args, http.MethodPost, "agent-members")
	case "rename":
		return a.runWorkflowRequest(ctx, args, http.MethodPatch, "agent-members/{agent}")
	case "revoke":
		return a.runWorkflowRequest(ctx, args, http.MethodDelete, "agent-members/{agent}")
	case "credentials":
		return a.runWorkflowRequest(ctx, args, http.MethodGet, "agent-members/{agent}/runner-credentials")
	case "issue-credential":
		return a.runWorkflowRequest(ctx, args, http.MethodPost, "agent-members/{agent}/runner-credentials")
	case "revoke-credential":
		return a.runWorkflowRequest(ctx, args, http.MethodDelete, "agent-members/{agent}/runner-credentials/{credential}")
	case "runs":
		return a.runWorkflowRequest(ctx, args, http.MethodGet, "agent-members/{agent}/runs")
	case "pause":
		return a.runWorkflowRequest(ctx, args, http.MethodPut, "agent-members/pause")
	default:
		return fmt.Errorf("unknown agent subcommand %q", args[0])
	}
}
