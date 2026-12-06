package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRuntimeHTTPClientStatus(t *testing.T) {
	var nilClient *runtimeHTTPClient
	status := nilClient.status()

	if status.Runtime != BackendRuntimeHTTP {
		t.Fatalf("nil status runtime = %q, want %q", status.Runtime, BackendRuntimeHTTP)
	}
	if status.State != RuntimeStateExternal {
		t.Fatalf("nil status state = %q, want %q", status.State, RuntimeStateExternal)
	}
	if status.Health != RuntimeHealthUnknown {
		t.Fatalf("nil status health = %q, want %q", status.Health, RuntimeHealthUnknown)
	}
	if status.BaseURL != "" {
		t.Fatalf("nil status base URL = %q, want empty", status.BaseURL)
	}

	baseURL := &url.URL{Scheme: "http", Host: "127.0.0.1:4321"}
	client := &runtimeHTTPClient{
		baseURL:       baseURL,
		secret:        "internal-secret-must-not-leak",
		pluginName:    "status-plugin",
		pluginVersion: "1.2.3",
	}
	status = client.status()

	if status.BaseURL != "http://127.0.0.1:4321" {
		t.Fatalf("status base URL = %q, want http://127.0.0.1:4321", status.BaseURL)
	}
	if status.Message != "external HTTP runtime is operator-managed" {
		t.Fatalf("status message = %q, want operator-managed message", status.Message)
	}
	if status.PluginName != "status-plugin" || status.PluginVersion != "1.2.3" {
		t.Fatalf("status identity = %q/%q, want status-plugin/1.2.3", status.PluginName, status.PluginVersion)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if strings.Contains(string(encoded), "internal-secret-must-not-leak") {
		t.Fatalf("status JSON leaked secret: %s", encoded)
	}
}

func TestRuntimeHTTPClientClose(t *testing.T) {
	var client *runtimeHTTPClient
	if err := client.close(context.Background()); err != nil {
		t.Fatalf("close() error = %v, want nil", err)
	}
}

func TestNewRuntimeHTTPClientAndParseLoopbackBaseURL(t *testing.T) {
	client, err := newRuntimeHTTPClient(nil)
	if err != nil {
		t.Fatalf("newRuntimeHTTPClient(nil) error = %v, want nil", err)
	}
	if client != nil {
		t.Fatalf("newRuntimeHTTPClient(nil) = %+v, want nil", client)
	}

	client, err = newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: " http://127.0.0.1:8123/runtime?ignored=true#frag "})
	if err != nil {
		t.Fatalf("newRuntimeHTTPClient(valid) error = %v", err)
	}
	if got := client.baseURL.String(); got != "http://127.0.0.1:8123/runtime" {
		t.Fatalf("base URL = %q, want query and fragment stripped", got)
	}

	tests := []struct {
		name    string
		backend *BackendConfig
		wantErr error
	}{
		{
			name:    "empty runtime",
			backend: &BackendConfig{},
			wantErr: ErrPluginRuntimeUnavailable,
		},
		{
			name:    "unsupported runtime",
			backend: &BackendConfig{Runtime: "docker", BaseURL: "http://127.0.0.1:8123"},
			wantErr: ErrPluginRuntimeUnsupported,
		},
		{
			name:    "invalid URL",
			backend: &BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http://%"},
		},
		{
			name:    "missing host",
			backend: &BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http:///runtime"},
		},
		{
			name:    "non HTTP scheme",
			backend: &BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "https://127.0.0.1:8123"},
		},
		{
			name:    "non loopback host",
			backend: &BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http://example.com"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newRuntimeHTTPClient(tt.backend)
			if err == nil {
				t.Fatalf("newRuntimeHTTPClient() error = nil, got client %+v", got)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestRuntimeHTTPClientInvokeHookAndRoute(t *testing.T) {
	pluginID := uuid.New()
	tenantID := uuid.New()
	var sawRoute bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/runtime/hooks/invoice":
			if r.Method != http.MethodPost {
				t.Errorf("hook method = %s, want POST", r.Method)
			}
			if got := r.Header.Get("X-Linchpin-Plugin-ID"); got != pluginID.String() {
				t.Errorf("hook plugin id header = %q, want %q", got, pluginID)
			}
			var payload runtimeHookPayload
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode hook payload: %v", err)
			}
			if payload.Handler != "/hooks/invoice" || payload.Event.Type != EventContactCreated {
				t.Errorf("hook payload = %+v, want handler and event", payload)
			}
			w.WriteHeader(http.StatusAccepted)
		case "/runtime/hooks/fail":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "failed")
		case "/runtime/routes/status":
			sawRoute = true
			if r.Method != http.MethodPut {
				t.Errorf("route method = %s, want PUT", r.Method)
			}
			if r.URL.RawQuery != "debug=true" {
				t.Errorf("route raw query = %q, want debug=true", r.URL.RawQuery)
			}
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("authorization header leaked to runtime: %q", got)
			}
			if got := r.Header.Get("Connection"); got != "" {
				t.Errorf("connection header leaked to runtime: %q", got)
			}
			if got := r.Header.Values("X-Request-ID"); len(got) != 2 {
				t.Errorf("X-Request-ID values = %v, want two copied values", got)
			}
			if got := r.Header.Get("X-Linchpin-Tenant-ID"); got != tenantID.String() {
				t.Errorf("tenant id header = %q, want %q", got, tenantID)
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "request body" {
				t.Errorf("route body = %q, want request body", body)
			}
			w.Header().Set("X-Runtime-Result", "ok")
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "route ok")
		case "/runtime/routes/empty":
			body, _ := io.ReadAll(r.Body)
			if len(body) != 0 {
				t.Errorf("empty route body = %q, want empty", body)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/runtime/routes/large":
			_, _ = io.WriteString(w, strings.Repeat("x", maxRuntimeBodySize+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	baseURL, err := parseLoopbackRuntimeBaseURL(server.URL + "/runtime?drop=true#fragment")
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	client := &runtimeHTTPClient{baseURL: baseURL, client: server.Client()}

	if got := client.handlerURL("", "debug=true"); got != server.URL+"/runtime/?debug=true" {
		t.Fatalf("empty handler URL = %q, want runtime root with query", got)
	}

	cloned := cloneRuntimeResponseHeaders(http.Header{
		"Te":       {"trailers"},
		"X-Result": {"one", "two"},
	})
	if got := cloned.Get("Te"); got != "" {
		t.Fatalf("hop-by-hop TE header copied: %q", got)
	}
	if got := cloned.Values("X-Result"); len(got) != 2 {
		t.Fatalf("X-Result values = %v, want two values", got)
	}

	err = client.invokeHook(context.Background(), pluginID, "invoice-plugin", HookConfig{Handler: "/hooks/invoice"}, Event{
		Type: EventContactCreated,
		Data: json.RawMessage(`{`),
	})
	if err == nil {
		t.Fatal("expected invokeHook JSON marshal error")
	}

	err = client.invokeHook(context.Background(), pluginID, "invoice-plugin", HookConfig{Handler: "/hooks/invoice"}, Event{Type: EventContactCreated})
	if err != nil {
		t.Fatalf("invokeHook(success) error = %v", err)
	}
	err = client.invokeHook(context.Background(), pluginID, "invoice-plugin", HookConfig{Handler: "/hooks/fail"}, Event{Type: EventContactCreated})
	if err == nil || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("invokeHook(fail) error = %v, want status 500", err)
	}

	resp, err := client.invokeRoute(
		context.Background(),
		pluginID,
		tenantID,
		RouteConfig{Handler: "routes/status"},
		http.MethodPut,
		"/status",
		"debug=true",
		http.Header{
			"Authorization": {"Bearer secret"},
			"Connection":    {"keep-alive"},
			"X-Request-ID":  {"req-1", "req-2"},
		},
		bytes.NewBufferString("request body"),
	)
	if err != nil {
		t.Fatalf("invokeRoute(success) error = %v", err)
	}
	if !sawRoute {
		t.Fatal("runtime route was not invoked")
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}
	if string(resp.Body) != "route ok" {
		t.Fatalf("body = %q, want route ok", resp.Body)
	}
	if got := resp.Header.Get("X-Runtime-Result"); got != "ok" {
		t.Fatalf("runtime result header = %q, want ok", got)
	}
	if got := resp.Header.Get("Connection"); got != "" {
		t.Fatalf("hop-by-hop response header was copied: %q", got)
	}

	_, err = client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/status"}, http.MethodPost, "/status", "", nil, strings.NewReader(strings.Repeat("x", maxRuntimeBodySize+1)))
	if err == nil || !errors.Is(err, ErrPluginRequestTooLarge) || !strings.Contains(err.Error(), "request body exceeds") {
		t.Fatalf("invokeRoute(large request) error = %v, want ErrPluginRequestTooLarge", err)
	}

	rec := httptest.NewRecorder()
	maxBytesBody := http.MaxBytesReader(rec, io.NopCloser(strings.NewReader(strings.Repeat("x", maxRuntimeBodySize+10))), maxRuntimeBodySize)
	_, err = client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/status"}, http.MethodPost, "/status", "", nil, maxBytesBody)
	if err == nil || !errors.Is(err, ErrPluginRequestTooLarge) {
		t.Fatalf("invokeRoute(MaxBytesReader large request) error = %v, want ErrPluginRequestTooLarge", err)
	}

	respNoBody, err := client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/empty"}, http.MethodGet, "/empty", "", nil, nil)
	if err != nil {
		t.Fatalf("invokeRoute(nil body) error = %v", err)
	}
	if respNoBody.StatusCode != http.StatusNoContent {
		t.Fatalf("invokeRoute(nil body) status = %d, want 204", respNoBody.StatusCode)
	}

	_, err = client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/status"}, http.MethodPost, "/status", "", nil, failingRuntimeReader{})
	if err == nil || !strings.Contains(err.Error(), "runtime read failed") {
		t.Fatalf("invokeRoute(read error) error = %v, want body read error", err)
	}

	_, err = client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/status"}, "bad\nmethod", "/status", "", nil, strings.NewReader(""))
	if err == nil {
		t.Fatal("expected invokeRoute invalid method error")
	}

	_, err = client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/large"}, http.MethodGet, "/large", "", nil, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "response body exceeds") {
		t.Fatalf("invokeRoute(large response) error = %v, want response size error", err)
	}
}

func TestRuntimeHTTPClientSecretAuthSeamsAndTimeout(t *testing.T) {
	first, err := newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http://127.0.0.1:8123"})
	if err != nil {
		t.Fatalf("first newRuntimeHTTPClient() error = %v", err)
	}
	second, err := newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http://127.0.0.1:8123"})
	if err != nil {
		t.Fatalf("second newRuntimeHTTPClient() error = %v", err)
	}
	if len(first.secret) != 64 || len(second.secret) != 64 {
		t.Fatalf("secret lengths = %d/%d, want 64 hex chars", len(first.secret), len(second.secret))
	}
	if first.secret == second.secret {
		t.Fatal("distinct runtime instances generated identical secrets")
	}

	t.Run("random read failure fails closed without leaking secret", func(t *testing.T) {
		prevRead := runtimeSecretRandRead
		t.Cleanup(func() { runtimeSecretRandRead = prevRead })
		runtimeSecretRandRead = func([]byte) (int, error) {
			return 0, errors.New("entropy exhausted")
		}
		_, err := newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: "http://127.0.0.1:8123"})
		if err == nil || !strings.Contains(err.Error(), "entropy exhausted") {
			t.Fatalf("expected rand failure error, got %v", err)
		}
	})

	t.Run("deterministic secret seam, inspection seam, and identity header isolation", func(t *testing.T) {
		prevGen := generateRuntimeSecret
		prevInspect := inspectRuntimeHTTPRequest
		t.Cleanup(func() {
			generateRuntimeSecret = prevGen
			inspectRuntimeHTTPRequest = prevInspect
		})

		generateRuntimeSecret = func() (string, error) {
			return "deterministic-runtime-secret", nil
		}
		var inspectedAuth []string
		inspectRuntimeHTTPRequest = func(req *http.Request) {
			inspectedAuth = append(inspectedAuth, req.Header.Get("Authorization"))
		}

		pluginID := uuid.New()
		tenantID := uuid.New()
		otherID := uuid.New()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer deterministic-runtime-secret" {
				t.Errorf("runtime auth = %q, want Bearer deterministic-runtime-secret", got)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if r.URL.Path == "/routes/echo" {
				if got := r.Header.Get(runtimeHeaderPluginID); got != pluginID.String() {
					t.Errorf("plugin ID = %q, want %q", got, pluginID)
				}
				if got := r.Header.Get(runtimeHeaderPluginName); got != "trusted-plugin" {
					t.Errorf("plugin name = %q, want trusted-plugin", got)
				}
				if got := r.Header.Get(runtimeHeaderTenantID); got != tenantID.String() {
					t.Errorf("tenant ID = %q, want %q", got, tenantID)
				}
				if got := r.Header.Get(runtimeHeaderEvent); got != "" {
					t.Errorf("spoofed event header leaked: %q", got)
				}
				if got := r.Header.Get("X-Linchpin-Spoof"); got != "" {
					t.Errorf("spoofed X-Open-Accounting header leaked: %q", got)
				}
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "ok")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		client, err := newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: server.URL})
		if err != nil {
			t.Fatalf("newRuntimeHTTPClient() error = %v", err)
		}
		client.pluginName = "trusted-plugin"
		client.pluginVersion = "2.0.0"

		if err := client.invokeHook(context.Background(), pluginID, "trusted-plugin", HookConfig{Handler: "/hooks/inv"}, Event{
			Type:     EventContactCreated,
			TenantID: tenantID,
		}); err != nil {
			t.Fatalf("invokeHook() error = %v", err)
		}

		spoofedHeaders := http.Header{
			"Authorization":          {"Bearer user-jwt-token"},
			"X-Linchpin-Plugin-ID":   {otherID.String()},
			"X-Linchpin-Plugin-Name": {"evil-plugin"},
			"X-Linchpin-Tenant-ID":   {otherID.String()},
			"X-Linchpin-Event":       {"spoof.event"},
			"X-Linchpin-Spoof":       {"bad"},
		}
		resp, err := client.invokeRoute(context.Background(), pluginID, tenantID, RouteConfig{Handler: "/routes/echo"}, http.MethodGet, "/echo", "", spoofedHeaders, nil)
		if err != nil {
			t.Fatalf("invokeRoute() error = %v", err)
		}
		if resp.StatusCode != http.StatusOK || string(resp.Body) != "ok" {
			t.Fatalf("unexpected response = %d %q", resp.StatusCode, resp.Body)
		}
		if len(inspectedAuth) != 2 || inspectedAuth[0] != "Bearer deterministic-runtime-secret" || inspectedAuth[1] != "Bearer deterministic-runtime-secret" {
			t.Fatalf("inspected authorizations = %v", inspectedAuth)
		}
	})

	t.Run("runtime timeout returns error without exposing secret", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		defer server.Close()
		defer close(release)

		client, err := newRuntimeHTTPClient(&BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: server.URL})
		if err != nil {
			t.Fatalf("newRuntimeHTTPClient() error = %v", err)
		}
		client.client.Timeout = 20 * time.Millisecond

		_, err = client.invokeRoute(context.Background(), uuid.New(), uuid.New(), RouteConfig{Handler: "/slow"}, http.MethodGet, "/slow", "", nil, nil)
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if strings.Contains(err.Error(), client.secret) {
			t.Fatalf("timeout error leaked runtime secret: %v", err)
		}
	})

	t.Run("response bodies are closed and bounded on hook and route calls", func(t *testing.T) {
		var hookBodyClosed, routeBodyClosed bool
		baseURL := &url.URL{Scheme: "http", Host: "127.0.0.1:1234"}
		client := &runtimeHTTPClient{
			baseURL: baseURL,
			secret:  "body-close-secret",
			client: &http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Path == "/hooks/close" {
						return &http.Response{
							StatusCode: http.StatusNoContent,
							Header:     make(http.Header),
							Body:       &trackingReadCloser{Reader: strings.NewReader(""), closed: &hookBodyClosed},
						}, nil
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     make(http.Header),
						Body:       &trackingReadCloser{Reader: strings.NewReader("ok"), closed: &routeBodyClosed},
					}, nil
				}),
			},
		}

		if err := client.invokeHook(context.Background(), uuid.New(), "close-plugin", HookConfig{Handler: "/hooks/close"}, Event{Type: EventContactCreated}); err != nil {
			t.Fatalf("invokeHook() error = %v", err)
		}
		if !hookBodyClosed {
			t.Fatal("hook response body was not closed")
		}

		resp, err := client.invokeRoute(context.Background(), uuid.New(), uuid.New(), RouteConfig{Handler: "/routes/close"}, http.MethodGet, "/close", "", nil, nil)
		if err != nil {
			t.Fatalf("invokeRoute() error = %v", err)
		}
		if string(resp.Body) != "ok" || !routeBodyClosed {
			t.Fatalf("route response body = %q closed=%v, want ok/true", resp.Body, routeBodyClosed)
		}
	})
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type trackingReadCloser struct {
	io.Reader
	closed *bool
}

func (r *trackingReadCloser) Close() error {
	*r.closed = true
	return nil
}

type failingRuntimeReader struct{}

func (failingRuntimeReader) Read([]byte) (int, error) {
	return 0, errors.New("runtime read failed")
}
