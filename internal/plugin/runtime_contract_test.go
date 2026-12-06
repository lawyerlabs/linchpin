package plugin

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sdkContractRouterFixture mirrors the runtime HTTP contract implemented by
// github.com/lawtrepreneur/sdk-accounting (types.go, hooks.go, router.go) using
// fixed test fixtures without introducing a cross-repo build dependency.
type sdkContractRouterFixture struct {
	mu           sync.Mutex
	secret       string
	healthHits   int
	hookCalls    []sdkHookCallRecord
	routeCalls   []sdkRouteCallRecord
	unauthorized int
}

type sdkHookCallRecord struct {
	AuthHeader       string
	HeaderPluginID   string
	HeaderPluginName string
	HeaderEvent      string
	Payload          sdkHookPayloadFixture
}

type sdkHookPayloadFixture struct {
	PluginID   string              `json:"plugin_id"`
	PluginName string              `json:"plugin_name"`
	Handler    string              `json:"handler"`
	Event      sdkEventDataFixture `json:"event"`
}

type sdkEventDataFixture struct {
	Type     string          `json:"type"`
	TenantID string          `json:"tenant_id"`
	Data     json.RawMessage `json:"data"`
	Time     time.Time       `json:"time"`
}

type sdkRouteCallRecord struct {
	AuthHeader       string
	HeaderPluginID   string
	HeaderPluginName string
	HeaderTenantID   string
	HeaderRoutePath  string
	HeaderMethod     string
	SpoofHeader      string
	RawQuery         string
	Body             string
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newSDKContractRouterFixture(secret string) *sdkContractRouterFixture {
	return &sdkContractRouterFixture{secret: secret}
}

func (f *sdkContractRouterFixture) authorized(req *http.Request) bool {
	const prefix = "Bearer "
	value := req.Header.Get("Authorization")
	if !strings.HasPrefix(value, prefix) || f.secret == "" {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(value, prefix))
	return len(token) == len(f.secret) && subtle.ConstantTimeCompare([]byte(token), []byte(f.secret)) == 1
}

func (f *sdkContractRouterFixture) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if !f.authorized(req) {
		f.mu.Lock()
		f.unauthorized++
		f.mu.Unlock()
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}

	switch req.URL.Path {
	case "/__linchpin/health":
		if req.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		f.healthHits++
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	case "/hooks/invoice":
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(req.Body, maxRuntimeBodySize+1))
		if err != nil || len(raw) > maxRuntimeBodySize {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		var payload sdkHookPayloadFixture
		if err := json.Unmarshal(raw, &payload); err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(payload.PluginID) == "" ||
			strings.TrimSpace(payload.PluginName) == "" ||
			strings.TrimSpace(payload.Handler) == "" ||
			strings.TrimSpace(payload.Event.Type) == "" ||
			strings.TrimSpace(payload.Event.TenantID) == "" {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.hookCalls = append(f.hookCalls, sdkHookCallRecord{
			AuthHeader:       req.Header.Get("Authorization"),
			HeaderPluginID:   req.Header.Get("X-Linchpin-Plugin-ID"),
			HeaderPluginName: req.Header.Get("X-Linchpin-Plugin-Name"),
			HeaderEvent:      req.Header.Get("X-Linchpin-Event"),
			Payload:          payload,
		})
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case "/routes/context":
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		record := sdkRouteCallRecord{
			AuthHeader:       req.Header.Get("Authorization"),
			HeaderPluginID:   req.Header.Get("X-Linchpin-Plugin-ID"),
			HeaderPluginName: req.Header.Get("X-Linchpin-Plugin-Name"),
			HeaderTenantID:   req.Header.Get("X-Linchpin-Tenant-ID"),
			HeaderRoutePath:  req.Header.Get("X-Linchpin-Route-Path"),
			HeaderMethod:     req.Header.Get("X-Linchpin-Route-Method"),
			SpoofHeader:      req.Header.Get("X-Linchpin-Custom-Spoof"),
			RawQuery:         req.URL.RawQuery,
			Body:             string(body),
		}
		f.mu.Lock()
		f.routeCalls = append(f.routeCalls, record)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-SDK-Contract", SupportedSDKContractVersion)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"plugin_id":    record.HeaderPluginID,
			"plugin_name":  record.HeaderPluginName,
			"tenant_id":    record.HeaderTenantID,
			"route_path":   record.HeaderRoutePath,
			"route_method": record.HeaderMethod,
			"query":        record.RawQuery,
			"body":         record.Body,
		})
	default:
		http.NotFound(w, req)
	}
}

func TestCrossRepoRuntimeContractAndTenantIdentityIsolation(t *testing.T) {
	prevGen := generateRuntimeSecret
	t.Cleanup(func() { generateRuntimeSecret = prevGen })

	const secret = "host-generated-sdk-contract-secret"
	generateRuntimeSecret = func() (string, error) {
		return secret, nil
	}

	fixture := newSDKContractRouterFixture(secret)
	server := httptest.NewServer(fixture)
	defer server.Close()

	pluginID := uuid.New()
	otherPluginID := uuid.New()
	tenantA := uuid.New()
	tenantB := uuid.New()
	disabledTenant := uuid.New()

	manifest := &Manifest{
		Name:               "sdk-contract-plugin",
		DisplayName:        "SDK Contract Plugin",
		Version:            "1.4.0",
		SDKContractVersion: SupportedSDKContractVersion,
		MinHostVersion:     "1.0.0",
		Permissions:        []string{"hooks:register", "routes:register"},
		Backend: &BackendConfig{
			Runtime: BackendRuntimeHTTP,
			BaseURL: server.URL,
			Hooks: []HookConfig{
				{Event: EventContactCreated, Handler: "/hooks/invoice"},
			},
			Routes: []RouteConfig{
				{Method: http.MethodPost, Path: "/context", Handler: "/routes/context"},
			},
		},
	}
	manifestJSON, err := manifest.ToJSON()
	require.NoError(t, err)

	repo := NewMockRepository()
	repo.plugins[pluginID] = &Plugin{
		ID:                 pluginID,
		Name:               manifest.Name,
		DisplayName:        manifest.DisplayName,
		Version:            manifest.Version,
		State:              StateInstalled,
		GrantedPermissions: []string{"hooks:register", "routes:register"},
		Manifest:           manifestJSON,
	}
	now := time.Now().UTC()
	repo.tenantPlugins[tenantA.String()+":"+pluginID.String()] = &TenantPlugin{
		ID:        uuid.New(),
		TenantID:  tenantA,
		PluginID:  pluginID,
		IsEnabled: true,
		EnabledAt: &now,
	}
	repo.tenantPlugins[tenantB.String()+":"+pluginID.String()] = &TenantPlugin{
		ID:        uuid.New(),
		TenantID:  tenantB,
		PluginID:  pluginID,
		IsEnabled: true,
		EnabledAt: &now,
	}

	var logBuf lockedBuffer
	prevLogger := log.Logger
	log.Logger = log.Output(&logBuf)
	t.Cleanup(func() { log.Logger = prevLogger })

	hooks := NewHookRegistry()
	service, err := NewServiceWithRepository(repo, hooks, t.TempDir()).WithHostVersion("1.5.0")
	require.NoError(t, err)

	require.NoError(t, service.EnablePlugin(context.Background(), pluginID, []string{"hooks:register", "routes:register"}))

	// Hook delivery matches SDK HookPayload and auth contract.
	event := Event{
		Type:     EventContactCreated,
		TenantID: tenantA,
		Data:     json.RawMessage(`{"invoice_id":"inv-42"}`),
		Time:     now,
	}
	require.NoError(t, hooks.Emit(context.Background(), event))

	fixture.mu.Lock()
	require.Len(t, fixture.hookCalls, 1)
	hookCall := fixture.hookCalls[0]
	fixture.mu.Unlock()
	assert.Equal(t, "Bearer "+secret, hookCall.AuthHeader)
	assert.Equal(t, pluginID.String(), hookCall.HeaderPluginID)
	assert.Equal(t, manifest.Name, hookCall.HeaderPluginName)
	assert.Equal(t, EventContactCreated, hookCall.HeaderEvent)
	assert.Equal(t, pluginID.String(), hookCall.Payload.PluginID)
	assert.Equal(t, manifest.Name, hookCall.Payload.PluginName)
	assert.Equal(t, "/hooks/invoice", hookCall.Payload.Handler)
	assert.Equal(t, tenantA.String(), hookCall.Payload.Event.TenantID)

	// Tenant A route request with forged headers and payload IDs cannot override host identity or tenant context.
	spoofedHeaders := http.Header{
		"Content-Type":            {"application/json"},
		"Authorization":           {"Bearer forged-client-token"},
		"X-Linchpin-Plugin-ID":    {otherPluginID.String()},
		"X-Linchpin-Plugin-Name":  {"hijacked-plugin"},
		"X-Linchpin-Tenant-ID":    {tenantB.String()},
		"X-Linchpin-Route-Path":   {"/admin/override"},
		"X-Linchpin-Route-Method": {http.MethodDelete},
		"X-Linchpin-Custom-Spoof": {"bad"},
	}
	forgedPayload := fmt.Sprintf(`{"tenant_id":%q,"plugin_id":%q,"plugin_name":"hijacked"}`, tenantB.String(), otherPluginID.String())

	respA, err := service.InvokeTenantPluginRoute(
		context.Background(),
		tenantA,
		pluginID,
		" post ",
		"context",
		"expand=lines",
		spoofedHeaders,
		strings.NewReader(forgedPayload),
	)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, respA.StatusCode)
	assert.Equal(t, SupportedSDKContractVersion, respA.Header.Get("X-SDK-Contract"))

	var echoedA map[string]string
	require.NoError(t, json.Unmarshal(respA.Body, &echoedA))
	assert.Equal(t, pluginID.String(), echoedA["plugin_id"])
	assert.Equal(t, manifest.Name, echoedA["plugin_name"])
	assert.Equal(t, tenantA.String(), echoedA["tenant_id"])
	assert.Equal(t, "/context", echoedA["route_path"])
	assert.Equal(t, http.MethodPost, echoedA["route_method"])
	assert.Equal(t, "expand=lines", echoedA["query"])

	// Tenant B request produces Tenant B context without leaking Tenant A.
	respB, err := service.InvokeTenantPluginRoute(
		context.Background(),
		tenantB,
		pluginID,
		http.MethodPost,
		"/context",
		"",
		http.Header{"Content-Type": {"application/json"}},
		strings.NewReader(`{"action":"ping"}`),
	)
	require.NoError(t, err)
	var echoedB map[string]string
	require.NoError(t, json.Unmarshal(respB.Body, &echoedB))
	assert.Equal(t, tenantB.String(), echoedB["tenant_id"])

	// Disabled tenant never reaches the runtime.
	_, err = service.InvokeTenantPluginRoute(
		context.Background(),
		disabledTenant,
		pluginID,
		http.MethodPost,
		"/context",
		"",
		nil,
		nil,
	)
	require.ErrorIs(t, err, ErrPluginNotEnabled)

	fixture.mu.Lock()
	require.Len(t, fixture.routeCalls, 2)
	assert.Equal(t, "Bearer "+secret, fixture.routeCalls[0].AuthHeader)
	assert.Empty(t, fixture.routeCalls[0].SpoofHeader)
	assert.Equal(t, tenantA.String(), fixture.routeCalls[0].HeaderTenantID)
	assert.Equal(t, tenantB.String(), fixture.routeCalls[1].HeaderTenantID)
	fixture.mu.Unlock()

	// Unauthenticated / mismatched bearer credentials are rejected with 401 by the SDK-shaped router.
	for _, badAuth := range []string{"", "Basic abc", "Bearer wrong-secret"} {
		for _, target := range []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/__linchpin/health"},
			{http.MethodPost, "/hooks/invoice"},
			{http.MethodPost, "/routes/context"},
		} {
			req, err := http.NewRequest(target.method, server.URL+target.path, nil)
			require.NoError(t, err)
			if badAuth != "" {
				req.Header.Set("Authorization", badAuth)
			}
			badResp, err := server.Client().Do(req)
			require.NoError(t, err)
			_ = badResp.Body.Close()
			assert.Equal(t, http.StatusUnauthorized, badResp.StatusCode)
		}
	}

	// Health endpoint with host-generated secret succeeds as SDK contract expects.
	healthReq, err := http.NewRequest(http.MethodGet, server.URL+"/__linchpin/health", nil)
	require.NoError(t, err)
	healthReq.Header.Set("Authorization", "Bearer "+secret)
	healthResp, err := server.Client().Do(healthReq)
	require.NoError(t, err)
	healthBody, err := io.ReadAll(healthResp.Body)
	_ = healthResp.Body.Close()
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, healthResp.StatusCode)
	assert.JSONEq(t, `{"status":"ok"}`, string(healthBody))

	// Diagnostic status includes plugin name/version/compatibility metadata and never leaks secret.
	status, err := service.GetPluginRuntimeStatus(context.Background(), pluginID)
	require.NoError(t, err)
	assert.Equal(t, manifest.Name, status.PluginName)
	assert.Equal(t, manifest.Version, status.PluginVersion)
	assert.Equal(t, SupportedSDKContractVersion, status.SDKContractVersion)
	assert.Equal(t, "1.0.0", status.MinHostVersion)

	statusJSON, err := json.Marshal(status)
	require.NoError(t, err)
	assert.NotContains(t, string(statusJSON), secret)
	assert.NotContains(t, logBuf.String(), secret)
}

func TestPackageRuntimeAuthIsolationAndSecretRedactionAcrossInstances(t *testing.T) {
	ctx := context.Background()
	pluginID := uuid.New()
	tenantID := uuid.New()

	pluginDir, manifest := createPackageRuntimePluginFixture(t, "isolated-pkg-plugin", []RouteConfig{
		{Method: http.MethodPost, Path: "/status", Handler: "/routes/status"},
	}, nil)
	manifest.SDKContractVersion = SupportedSDKContractVersion
	manifest.MinHostVersion = "1.0.0"
	manifestJSON, err := manifest.ToJSON()
	require.NoError(t, err)

	repo := NewMockRepository()
	repo.plugins[pluginID] = &Plugin{
		ID:                 pluginID,
		Name:               manifest.Name,
		DisplayName:        manifest.DisplayName,
		Version:            manifest.Version,
		State:              StateInstalled,
		GrantedPermissions: []string{"routes:register"},
		Manifest:           manifestJSON,
	}
	now := time.Now().UTC()
	repo.tenantPlugins[tenantID.String()+":"+pluginID.String()] = &TenantPlugin{
		ID:        uuid.New(),
		TenantID:  tenantID,
		PluginID:  pluginID,
		IsEnabled: true,
		EnabledAt: &now,
	}

	var logBuf lockedBuffer
	prevLogger := log.Logger
	log.Logger = log.Output(&logBuf)
	t.Cleanup(func() { log.Logger = prevLogger })

	service, err := NewServiceWithRepository(repo, nil, pluginDir).WithHostVersion("1.2.0")
	require.NoError(t, err)
	require.NoError(t, service.EnablePlugin(ctx, pluginID, []string{"routes:register"}))
	t.Cleanup(func() { _ = service.DisablePlugin(ctx, pluginID) })

	loadedA, ok := service.GetLoadedPlugin(manifest.Name)
	require.True(t, ok)
	procA, ok := loadedA.Runtime.(*packageRuntimeProcess)
	require.True(t, ok)
	secretA := procA.secret
	require.Len(t, secretA, 64)

	// Unauthenticated request directly to package runtime loopback address is rejected with 401.
	req, err := http.NewRequest(http.MethodGet, procA.baseURL.String()+"/__linchpin/health", nil)
	require.NoError(t, err)
	unauthResp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = unauthResp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, unauthResp.StatusCode)

	// Reusing another runtime's secret is rejected with 401.
	reqWrong, err := http.NewRequest(http.MethodPost, procA.baseURL.String()+"/routes/status", strings.NewReader(`{}`))
	require.NoError(t, err)
	reqWrong.Header.Set("Authorization", "Bearer different-runtime-secret")
	wrongResp, err := http.DefaultClient.Do(reqWrong)
	require.NoError(t, err)
	_ = wrongResp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, wrongResp.StatusCode)

	// Even if process stdout/stderr emits its secret, status and JSON redact it completely.
	_, _ = procA.output.Write([]byte("debug secret=" + secretA))
	statusA, err := service.GetPluginRuntimeStatus(ctx, pluginID)
	require.NoError(t, err)
	assert.Equal(t, manifest.Name, statusA.PluginName)
	assert.Equal(t, manifest.Version, statusA.PluginVersion)
	assert.Equal(t, SupportedSDKContractVersion, statusA.SDKContractVersion)
	assert.Equal(t, "1.0.0", statusA.MinHostVersion)
	assert.NotContains(t, statusA.LastOutput, secretA)
	assert.Contains(t, statusA.LastOutput, "[REDACTED]")
	statusJSON, err := json.Marshal(statusA)
	require.NoError(t, err)
	assert.NotContains(t, string(statusJSON), secretA)

	// Restarting runtime issues a brand-new secret and rejects the previous runtime's secret.
	restarted, err := service.RestartPluginRuntime(ctx, pluginID)
	require.NoError(t, err)
	assert.Equal(t, RuntimeStateRunning, restarted.State)
	loadedB, ok := service.GetLoadedPlugin(manifest.Name)
	require.True(t, ok)
	procB, ok := loadedB.Runtime.(*packageRuntimeProcess)
	require.True(t, ok)
	assert.NotEqual(t, secretA, procB.secret)

	reuseOldSecretReq, err := http.NewRequest(http.MethodGet, procB.baseURL.String()+"/__linchpin/health", nil)
	require.NoError(t, err)
	reuseOldSecretReq.Header.Set("Authorization", "Bearer "+secretA)
	reuseResp, err := http.DefaultClient.Do(reuseOldSecretReq)
	require.NoError(t, err)
	_ = reuseResp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, reuseResp.StatusCode)

	assert.NotContains(t, logBuf.String(), secretA)
	assert.NotContains(t, logBuf.String(), procB.secret)
}

func TestCompatibilityGatesRejectBeforeSubprocessOrNetworkStart(t *testing.T) {
	ctx := context.Background()

	t.Run("incompatible manifests fail EnablePlugin LoadPlugin RestartPluginRuntime and InvokeTenantPluginRoute without probing", func(t *testing.T) {
		prevCmd := packageRuntimeCommandContext
		t.Cleanup(func() { packageRuntimeCommandContext = prevCmd })
		packageRuntimeCommandContext = func(context.Context, string, ...string) *exec.Cmd {
			t.Fatal("package subprocess must not start on compatibility rejection")
			return nil
		}

		networkHits := 0
		probeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			networkHits++
			w.WriteHeader(http.StatusOK)
		}))
		defer probeServer.Close()

		cases := []struct {
			name        string
			hostVersion string
			plugin      *Plugin
			manifest    *Manifest
			wantErr     error
			wantSub     string
		}{
			{
				name:        "unsupported sdk_contract_version",
				hostVersion: "1.5.0",
				plugin:      &Plugin{ID: uuid.New(), Name: "bad-sdk", Version: "1.0.0", State: StateInstalled},
				manifest: &Manifest{
					Name:               "bad-sdk",
					DisplayName:        "Bad SDK",
					Version:            "1.0.0",
					SDKContractVersion: "v2",
					Permissions:        []string{"routes:register"},
					Backend:            &BackendConfig{Runtime: BackendRuntimeHTTP, BaseURL: probeServer.URL, Routes: []RouteConfig{{Method: http.MethodGet, Path: "/s", Handler: "/s"}}},
				},
				wantErr: ErrUnsupportedSDKContractVersion,
				wantSub: "host supports v1",
			},
			{
				name:        "newer min_host_version",
				hostVersion: "1.2.0",
				plugin:      &Plugin{ID: uuid.New(), Name: "new-host", Version: "1.0.0", State: StateInstalled},
				manifest: &Manifest{
					Name:           "new-host",
					DisplayName:    "New Host",
					Version:        "1.0.0",
					MinHostVersion: "2.0.0",
					Permissions:    []string{"routes:register"},
					Backend:        &BackendConfig{Runtime: BackendRuntimePackage, Package: "backend", Executable: "bin/run", Routes: []RouteConfig{{Method: http.MethodGet, Path: "/s", Handler: "/s"}}},
				},
				wantErr: ErrIncompatibleHostVersion,
				wantSub: "upgrade host",
			},
			{
				name:        "unknown host version with min_host_version",
				hostVersion: "",
				plugin:      &Plugin{ID: uuid.New(), Name: "unknown-host", Version: "1.0.0", State: StateInstalled},
				manifest: &Manifest{
					Name:           "unknown-host",
					DisplayName:    "Unknown Host",
					Version:        "1.0.0",
					MinHostVersion: "1.0.0",
				},
				wantErr: ErrIncompatibleHostVersion,
				wantSub: "host version is unknown",
			},
			{
				name:        "invalid min_host_version semver",
				hostVersion: "1.0.0",
				plugin:      &Plugin{ID: uuid.New(), Name: "bad-min-host", Version: "1.0.0", State: StateInstalled},
				manifest: &Manifest{
					Name:           "bad-min-host",
					DisplayName:    "Bad Min Host",
					Version:        "1.0.0",
					MinHostVersion: "bad",
				},
				wantErr: ErrIncompatibleHostVersion,
				wantSub: "invalid min_host_version",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				manifestJSON, err := tc.manifest.ToJSON()
				require.NoError(t, err)
				repo := NewMockRepository()
				p := *tc.plugin
				p.Manifest = manifestJSON
				repo.plugins[p.ID] = &p

				service := NewServiceWithRepository(repo, nil, t.TempDir())
				if tc.hostVersion != "" {
					service, err = service.WithHostVersion(tc.hostVersion)
					require.NoError(t, err)
				}

				// EnablePlugin rejects before flipping DB state.
				err = service.EnablePlugin(ctx, p.ID, tc.manifest.Permissions)
				require.ErrorIs(t, err, tc.wantErr)
				assert.Contains(t, err.Error(), tc.wantSub)
				assert.Equal(t, StateInstalled, repo.plugins[p.ID].State)

				// loadPlugin records failure without starting runtime.
				err = service.loadPlugin(&p, tc.manifest)
				require.ErrorIs(t, err, tc.wantErr)
				status, statusErr := service.GetPluginRuntimeStatus(ctx, p.ID)
				require.NoError(t, statusErr)
				if tc.manifest.Backend != nil && tc.manifest.Backend.Runtime == BackendRuntimePackage {
					assert.Equal(t, RuntimeStateFailed, status.State)
					assert.Contains(t, status.LastError, tc.wantSub)
				}

				// RestartPluginRuntime and InvokeTenantPluginRoute also reject cleanly before runtime start.
				p.State = StateEnabled
				if tc.manifest.Backend != nil && tc.manifest.Backend.Runtime == BackendRuntimePackage {
					_, err = service.RestartPluginRuntime(ctx, p.ID)
					require.ErrorIs(t, err, tc.wantErr)
				}
				if tc.manifest.Backend != nil && len(tc.manifest.Backend.Routes) > 0 {
					tenantID := uuid.New()
					repo.tenantPlugins[tenantID.String()+":"+p.ID.String()] = &TenantPlugin{
						ID:        uuid.New(),
						TenantID:  tenantID,
						PluginID:  p.ID,
						IsEnabled: true,
					}
					_, err = service.InvokeTenantPluginRoute(ctx, tenantID, p.ID, http.MethodGet, "/s", "", nil, nil)
					require.ErrorIs(t, err, tc.wantErr)
				}
				_, err = service.backendRuntimeForPluginWithStats(&p, tc.manifest, packageRuntimeStats{})
				require.ErrorIs(t, err, tc.wantErr)
			})
		}

		assert.Zero(t, networkHits, "incompatible manifests must never probe runtime network endpoint")
	})

	t.Run("InstallPlugin rejects manifest requiring newer host version before DB insert", func(t *testing.T) {
		installWave6FakePluginGit(t, `name: compat-install
display_name: Compat Install
version: 1.0.0
license: MIT
sdk_contract_version: v1
min_host_version: 2.5.0
`, true)
		repo := NewMockRepository()
		service, err := NewServiceWithRepository(repo, nil, t.TempDir()).WithHostVersion("1.0.0")
		require.NoError(t, err)

		installed, err := service.InstallPlugin(ctx, "https://github.com/owner/compat-install")
		assert.Nil(t, installed)
		require.ErrorIs(t, err, ErrIncompatibleHostVersion)
		assert.Empty(t, repo.plugins)
	})

	t.Run("EnablePlugin and validateRuntimeCompatibility enforce plugin identity fields", func(t *testing.T) {
		repo := NewMockRepository()
		service := NewServiceWithRepository(repo, nil, t.TempDir())

		require.NoError(t, service.validateRuntimeCompatibility(nil, nil))
		assert.Equal(t, "", resolvedPluginName(nil, nil))
		assert.Equal(t, "", resolvedPluginVersion(nil, nil))
		assert.Equal(t, "from-manifest", resolvedPluginName(nil, &Manifest{Name: "from-manifest"}))
		assert.Equal(t, "1.0.0", resolvedPluginVersion(nil, &Manifest{Version: "1.0.0"}))

		identityErrs := []struct {
			name     string
			plugin   *Plugin
			manifest *Manifest
			want     string
		}{
			{
				name:     "invalid manifest name",
				manifest: &Manifest{Name: "Bad_Name", Version: "1.0.0"},
				want:     "invalid plugin name",
			},
			{
				name:     "mismatched manifest name vs plugin",
				plugin:   &Plugin{Name: "plugin-a"},
				manifest: &Manifest{Name: "plugin-b", Version: "1.0.0"},
				want:     "does not match plugin",
			},
			{
				name:     "invalid manifest version",
				manifest: &Manifest{Name: "plugin-a", Version: "v1"},
				want:     "must be valid semver",
			},
			{
				name:     "mismatched manifest version vs plugin",
				plugin:   &Plugin{Name: "plugin-a", Version: "1.0.0"},
				manifest: &Manifest{Name: "plugin-a", Version: "2.0.0"},
				want:     "does not match plugin version",
			},
			{
				name:     "invalid plugin version when manifest omits version",
				plugin:   &Plugin{Name: "plugin-a", Version: "not-semver"},
				manifest: &Manifest{Name: "plugin-a"},
				want:     "must be valid semver",
			},
			{
				name:     "compatibility metadata requires manifest name",
				manifest: &Manifest{Version: "1.0.0", SDKContractVersion: SupportedSDKContractVersion},
				want:     "plugin name is required",
			},
			{
				name:     "compatibility metadata requires plugin version",
				manifest: &Manifest{Name: "plugin-a", SDKContractVersion: SupportedSDKContractVersion},
				want:     "plugin version is required",
			},
		}

		for _, tc := range identityErrs {
			t.Run(tc.name, func(t *testing.T) {
				err := service.validateRuntimeCompatibility(tc.plugin, tc.manifest)
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.want)
			})
		}

		missingNameID := uuid.New()
		repo.plugins[missingNameID] = &Plugin{
			ID:       missingNameID,
			Name:     "missing-name",
			State:    StateInstalled,
			Manifest: json.RawMessage(`{"version":"1.0.0"}`),
		}
		err := service.EnablePlugin(ctx, missingNameID, nil)
		require.ErrorContains(t, err, "plugin name is required")

		missingVersionID := uuid.New()
		repo.plugins[missingVersionID] = &Plugin{
			ID:       missingVersionID,
			Name:     "missing-version",
			State:    StateInstalled,
			Manifest: json.RawMessage(`{"name":"missing-version"}`),
		}
		err = service.EnablePlugin(ctx, missingVersionID, nil)
		require.ErrorContains(t, err, "plugin version is required")
	})

	t.Run("non-loopback runtime URLs rejected across validation and invocation", func(t *testing.T) {
		for _, badURL := range []string{
			"http://example.com",
			"https://127.0.0.1:8080",
			"http://10.0.0.5:8080",
			"http://192.168.1.10:8080",
		} {
			manifest := &Manifest{
				Name:               "remote-plugin",
				DisplayName:        "Remote Plugin",
				Version:            "1.0.0",
				SDKContractVersion: SupportedSDKContractVersion,
				Permissions:        []string{"routes:register"},
				Backend: &BackendConfig{
					Runtime: BackendRuntimeHTTP,
					BaseURL: badURL,
					Routes:  []RouteConfig{{Method: http.MethodGet, Path: "/status", Handler: "/status"}},
				},
			}
			require.Error(t, manifest.Validate(), "expected Validate error for %s", badURL)
			_, err := newRuntimeHTTPClient(manifest.Backend)
			require.Error(t, err, "expected client error for %s", badURL)
		}
	})

	t.Run("decorateRuntimeStatus fills missing version and compatibility metadata", func(t *testing.T) {
		pluginID := uuid.New()
		manifest := &Manifest{
			Name:               "status-plugin",
			Version:            "2.1.0",
			SDKContractVersion: SupportedSDKContractVersion,
			MinHostVersion:     "1.0.0",
		}
		plugin := &Plugin{ID: pluginID, Name: "status-plugin"}
		decorated := decorateRuntimeStatus(plugin, manifest, PluginRuntimeStatus{Runtime: BackendRuntimeHTTP})
		assert.Equal(t, "2.1.0", decorated.PluginVersion)
		assert.Equal(t, SupportedSDKContractVersion, decorated.SDKContractVersion)
		assert.Equal(t, "1.0.0", decorated.MinHostVersion)

		// Also cover baseRuntimeStatus fallback when manifest carries name while plugin is nil.
		manifestOnly := baseRuntimeStatus(nil, manifest)
		assert.Equal(t, "status-plugin", manifestOnly.PluginName)
		assert.Equal(t, "2.1.0", manifestOnly.PluginVersion)
		assert.Equal(t, SupportedSDKContractVersion, manifestOnly.SDKContractVersion)
		assert.Equal(t, "1.0.0", manifestOnly.MinHostVersion)
	})
}
