package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentRunnerLifecycle(t *testing.T) {
	const runner = auth.RunnerTokenPrefix + "synthetic"
	const run = auth.RunTokenPrefix + "synthetic"
	t.Setenv("OA_AGENT_RUNNER_TOKEN", runner)
	t.Setenv("OA_API_TOKEN", "unused-personal-secret")
	for _, tc := range []struct {
		name                        string
		firstRead, generate, submit int
		want                        string
	}{
		{"finished", 503, 200, 201, "finished"},
		{"denied read", 403, 0, 0, "failed"},
		{"provider failure", 200, 503, 0, "failed"},
		{"stale draft", 200, 200, 409, "failed"},
		{"invalid draft", 200, 200, 0, "failed"},
		{"second read fails", 502, 0, 0, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, taskID := uuid.NewString(), uuid.NewString()
			work := "/api/v1/agent-work/" + taskID
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var mu sync.Mutex
			var paths []string
			var terminal map[string]string
			checkToken := func(r *http.Request, want string) {
				if got := r.Header.Get("Authorization"); got != "Bearer "+want {
					t.Error("wrong credential type on", r.URL.Path)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				paths = append(paths, r.URL.Path)
				switch r.URL.Path {
				case "/api/v1/agent-runs/claim":
					assert.Equal(t, http.MethodPost, r.Method)
					checkToken(r, runner)
					_ = json.NewEncoder(w).Encode(tasks.RunClaim{ID: id, TaskID: taskID, Token: run, Instructions: "secret instructions"})
				case "/api/v1/agent-runs/" + id:
					assert.Equal(t, http.MethodPatch, r.Method)
					checkToken(r, runner)
					var input map[string]string
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Error(err)
					}
					if input["status"] != "" {
						terminal = input
						cancel()
					}
					w.WriteHeader(204)
				case "/api/v1/agent-work/" + taskID:
					assert.Equal(t, http.MethodGet, r.Method)
					checkToken(r, run)
					code := tc.firstRead
					if tc.name == "finished" && countRunnerPath(paths, work) == 2 {
						code = 200
					}
					w.WriteHeader(code)
					if code == 200 {
						fmt.Fprint(w, `{"draft_version":2,"task":{"description":"secret matter"}}`)
					} else {
						fmt.Fprint(w, `{"error":"secret provider error"}`)
					}
				case "/api/v1/agent-work/" + taskID + "/generate-draft":
					assert.Equal(t, http.MethodPost, r.Method)
					checkToken(r, run)
					if r.Method != "POST" || r.ContentLength > 0 {
						t.Error("generation must have an empty POST body")
					}
					w.WriteHeader(tc.generate)
					if tc.generate != 200 {
						fmt.Fprint(w, `{"error":"secret provider error"}`)
					} else if tc.name == "invalid draft" {
						fmt.Fprint(w, `{"body":""}`)
					} else {
						fmt.Fprint(w, `{"body":"secret draft","source_refs":["document-ref"]}`)
					}
				case "/api/v1/agent-work/" + taskID + "/drafts":
					assert.Equal(t, http.MethodPost, r.Method)
					checkToken(r, run)
					var body struct {
						Body       string
						SourceRefs []string `json:"source_refs"`
						Version    int      `json:"expected_version"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Body != "secret draft" || body.Version != 2 || !slices.Equal(body.SourceRefs, []string{"document-ref"}) {
						t.Error("wrong draft payload")
					}
					w.WriteHeader(tc.submit)
				default:
					t.Error("unexpected path", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			a := cliApp{stdout: &stdout, stderr: &stderr}
			guard := time.AfterFunc(5*time.Second, cancel)
			defer guard.Stop()
			require.NoError(t, a.run(ctx, []string{"agent", "run", "--base-url", server.URL}))
			mu.Lock()
			defer mu.Unlock()
			require.Equal(t, tc.want, terminal["status"])
			require.NotContains(t, terminal["progress"], "secret")
			require.Zero(t, stdout.Len())
			require.Contains(t, stderr.String(), id)
			for _, secret := range []string{"secret", runner, run} {
				require.NotContains(t, stderr.String(), secret)
			}
			require.LessOrEqual(t, countRunnerPath(paths, work), 2)
			require.LessOrEqual(t, countRunnerPath(paths, work+"/generate-draft"), 1)
			require.LessOrEqual(t, countRunnerPath(paths, work+"/drafts"), 1)
		})
	}
}

func countRunnerPath(paths []string, path string) int {
	n := 0
	for _, p := range paths {
		if p == path {
			n++
		}
	}
	return n
}

func TestAgentRunnerIdleAndRestrictions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	a := cliApp{stdout: &stdout, stderr: &stderr}
	t.Setenv("OA_AGENT_RUNNER_TOKEN", "")
	require.ErrorContains(t, a.run(t.Context(), []string{"agent", "run"}), "OA_AGENT_RUNNER_TOKEN")
	t.Setenv("OA_AGENT_RUNNER_TOKEN", auth.RunnerTokenPrefix+"test")
	require.Error(t, a.run(t.Context(), []string{"agent", "run", "oops"}))
	require.ErrorContains(t, a.run(t.Context(), []string{"agent", "run", "--bogus"}), "flag provided but not defined")
	for _, u := range []string{"https://id:password@example.com", "http://example.com", "https://[broken"} {
		require.Error(t, a.run(t.Context(), []string{"agent", "run", "--base-url", u}))
	}
	var secondCalls int
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls++
		t.Error("followed redirect with credentials")
	}))
	defer dest.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	require.ErrorContains(t, a.run(t.Context(), []string{"agent", "run", "--base-url", redirect.URL}), "HTTP 307")
	require.Zero(t, secondCalls)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var claimCount int
	idle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claimCount++
		w.WriteHeader(204)
		time.AfterFunc(25*time.Millisecond, cancel)
	}))
	defer idle.Close()
	t.Setenv("OA_BASE_URL", idle.URL)
	require.NoError(t, a.run(ctx, []string{"agent", "run"}))
	require.Equal(t, 1, claimCount)
	require.False(t, strings.Contains(stderr.String(), auth.RunnerTokenPrefix))
}

func TestAgentRunnerCancellationReportsClaim(t *testing.T) {
	const runner = auth.RunnerTokenPrefix + "cancel-test"
	const run = auth.RunTokenPrefix + "cancel-test"
	t.Setenv("OA_AGENT_RUNNER_TOKEN", runner)
	id, taskID := uuid.NewString(), uuid.NewString()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	status := make(chan string, 1)
	work := "/api/v1/agent-work/" + taskID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent-runs/claim":
			_ = json.NewEncoder(w).Encode(tasks.RunClaim{ID: id, TaskID: taskID, Token: run})
		case work:
			_, _ = fmt.Fprint(w, `{"draft_version":0}`)
		case work + "/generate-draft":
			cancel()
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
				t.Error("generation continued after cancellation")
			}
		case "/api/v1/agent-runs/" + id:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["status"] != "" {
				status <- body["status"]
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected request after cancellation", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	var logs bytes.Buffer
	a := cliApp{stdout: &logs, stderr: &logs}
	require.NoError(t, a.run(ctx, []string{"agent", "run", "--base-url", server.URL}))
	select {
	case got := <-status:
		require.Equal(t, cancelledRunStatus, got)
	default:
		t.Fatal("missing terminal report")
	}
}

func TestAgentRunnerClaimAndReportFailures(t *testing.T) {
	const runner = auth.RunnerTokenPrefix + "branch-test"
	const run = auth.RunTokenPrefix + "branch-test"
	t.Setenv("OA_AGENT_RUNNER_TOKEN", runner)
	for _, tc := range []struct {
		name    string
		handler func(cancel context.CancelFunc, id, taskID string) http.HandlerFunc
		wantErr string
		wantLog string
	}{
		{
			name: "canceled during claim",
			handler: func(cancel context.CancelFunc, _, _ string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					cancel()
					<-r.Context().Done()
				}
			},
		},
		{
			name: "claim temporarily unavailable",
			handler: func(cancel context.CancelFunc, _, _ string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					time.AfterFunc(25*time.Millisecond, cancel)
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			},
			wantLog: "Claim unavailable",
		},
		{
			name: "invalid claim",
			handler: func(context.CancelFunc, string, string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					_ = json.NewEncoder(w).Encode(tasks.RunClaim{ID: "not-a-uuid", TaskID: "not-a-uuid", Token: run})
				}
			},
			wantErr: "invalid agent run claim",
		},
		{
			name: "progress and terminal reports rejected",
			handler: func(cancel context.CancelFunc, id, taskID string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/api/v1/agent-runs/claim":
						_ = json.NewEncoder(w).Encode(tasks.RunClaim{ID: id, TaskID: taskID, Token: run})
					case "/api/v1/agent-runs/" + id:
						var body map[string]string
						_ = json.NewDecoder(r.Body).Decode(&body)
						if body["status"] != "" {
							assert.Equal(t, "progress report failed (HTTP 400)", body["progress"])
							cancel()
						}
						w.WriteHeader(http.StatusBadRequest)
					default:
						t.Error("unexpected path", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}
			},
			wantLog: "terminal report unconfirmed",
		},
		{
			name: "task without draft version",
			handler: func(cancel context.CancelFunc, id, taskID string) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/api/v1/agent-runs/claim":
						_ = json.NewEncoder(w).Encode(tasks.RunClaim{ID: id, TaskID: taskID, Token: run})
					case "/api/v1/agent-work/" + taskID:
						_, _ = fmt.Fprint(w, `{}`)
					case "/api/v1/agent-runs/" + id:
						var body map[string]string
						_ = json.NewDecoder(r.Body).Decode(&body)
						if body["status"] != "" {
							assert.Equal(t, "assigned task has no valid draft version", body["progress"])
							cancel()
						}
						w.WriteHeader(http.StatusNoContent)
					default:
						t.Error("unexpected path", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}
			},
			wantLog: "failed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			guard := time.AfterFunc(5*time.Second, cancel)
			defer guard.Stop()
			server := httptest.NewServer(tc.handler(cancel, uuid.NewString(), uuid.NewString()))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			a := cliApp{stdout: &stdout, stderr: &stderr}
			err := a.run(ctx, []string{"agent", "run", "--base-url", server.URL})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Contains(t, stderr.String(), tc.wantLog)
			require.NotContains(t, stderr.String(), runner)
		})
	}
}
