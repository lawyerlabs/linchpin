package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tasks"
)

const runnerPollInterval = 30 * time.Second
const cancelledRunStatus = "cancelled" //nolint:misspell // Persisted run status.

func (a *cliApp) runAgentRunner(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("agent run", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	base := fs.String("base-url", defaultBaseURL(), "Linchpin API base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected arguments to agent run")
	}
	credential := strings.TrimSpace(os.Getenv("OA_AGENT_RUNNER_TOKEN"))
	if !strings.HasPrefix(credential, auth.RunnerTokenPrefix) {
		return errors.New("set OA_AGENT_RUNNER_TOKEN to an issued runner credential")
	}
	client := newAPIClient(*base, "")
	location, err := url.Parse(client.baseURL)
	if err != nil || location.User != nil || location.Hostname() == "" || location.RawQuery != "" || location.Fragment != "" {
		return errors.New("invalid runner API base URL")
	}
	loopbackHTTP := location.Scheme == "http" && (location.Hostname() == "localhost" || net.ParseIP(location.Hostname()).IsLoopback())
	if location.Scheme != "https" && !loopbackHTTP {
		return errors.New("runner credentials require HTTPS or a loopback HTTP address")
	}
	// Redirects could replay a secret or draft to a different service.
	client.httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	defer client.httpClient.CloseIdleConnections()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	for ctx.Err() == nil {
		var claim *tasks.RunClaim
		err := client.request(ctx, http.MethodPost, "/api/v1/agent-runs/claim", nil, credential, &claim)
		if ctx.Err() != nil && claim == nil {
			break
		}
		switch {
		case err != nil && !runnerTransient(err):
			return runnerError("claim rejected", err)
		case err != nil:
			_, _ = fmt.Fprintln(a.stderr, "Claim unavailable. Polling again in 30 seconds.")
		case claim != nil:
			if uuid.Validate(claim.ID) != nil || uuid.Validate(claim.TaskID) != nil || !strings.HasPrefix(claim.Token, auth.RunTokenPrefix) {
				return errors.New("invalid agent run claim")
			}
			a.processAgentRun(ctx, client, credential, *claim)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(runnerPollInterval):
		}
	}
	return nil
}

// Keep API response bodies, provider errors and matter content out of logs and progress.
func runnerError(stage string, err error) error {
	var apiErr *apiStatusError
	if errors.As(err, &apiErr) {
		return fmt.Errorf("%s (HTTP %d)", stage, apiErr.code)
	}
	return errors.New(stage)
}

func runnerTransient(err error) bool {
	var apiErr *apiStatusError
	if errors.As(err, &apiErr) {
		return apiErr.code == 408 || apiErr.code == 429 || apiErr.code >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr) && !errors.Is(err, context.Canceled)
}

func (a *cliApp) processAgentRun(ctx context.Context, client *apiClient, credential string, claim tasks.RunClaim) {
	_, _ = fmt.Fprintf(a.stderr, "Run %s claimed for task %s\n", claim.ID, claim.TaskID)
	reportPath := "/api/v1/agent-runs/" + claim.ID
	err := client.request(ctx, http.MethodPatch, reportPath, map[string]string{"progress": "Preparing draft"}, credential, nil)
	if err != nil {
		err = runnerError("progress report failed", err)
	} else {
		err = createAgentDraft(ctx, client, claim)
	}
	result := map[string]string{"status": "finished"}
	if err != nil {
		if ctx.Err() != nil {
			result["status"] = cancelledRunStatus
		} else {
			result["status"] = "failed"
			result["progress"] = err.Error()
		}
	}
	// The terminal update must have a bounded chance to reach Linchpin after SIGTERM.
	reportCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if reportErr := client.request(reportCtx, http.MethodPatch, reportPath, result, credential, nil); reportErr != nil {
		_, _ = fmt.Fprintf(a.stderr, "Run %s %s; terminal report unconfirmed\n", claim.ID, result["status"])
		return
	}
	_, _ = fmt.Fprintf(a.stderr, "Run %s %s\n", claim.ID, result["status"])
}

func createAgentDraft(ctx context.Context, client *apiClient, claim tasks.RunClaim) error {
	path := "/api/v1/agent-work/" + claim.TaskID
	var task struct {
		DraftVersion *int `json:"draft_version"`
	}
	load := func() error { return client.request(ctx, http.MethodGet, path, nil, claim.Token, &task) }
	err := load()
	// Reading is repeatable. Replaying a generation or submission after a lost reply could duplicate work.
	if ctx.Err() == nil && runnerTransient(err) {
		err = load()
	}
	if err != nil {
		return runnerError("assigned task unavailable", err)
	}
	if task.DraftVersion == nil || *task.DraftVersion < 0 {
		return errors.New("assigned task has no valid draft version")
	}
	var draft struct {
		Body       string   `json:"body"`
		SourceRefs []string `json:"source_refs"`
	}
	generation := *client.httpClient
	generation.Timeout = 5 * time.Minute
	model := apiClient{baseURL: client.baseURL, httpClient: &generation}
	if err = model.request(ctx, http.MethodPost, path+"/generate-draft", nil, claim.Token, &draft); err != nil {
		return runnerError("draft generation failed", err)
	}
	if strings.TrimSpace(draft.Body) == "" {
		return errors.New("draft generation returned an empty draft")
	}
	payload := map[string]any{"expected_version": *task.DraftVersion, "body": draft.Body, "source_refs": draft.SourceRefs}
	if err = client.request(ctx, http.MethodPost, path+"/drafts", payload, claim.Token, nil); err != nil {
		return runnerError("draft submission unconfirmed", err)
	}
	return nil
}
