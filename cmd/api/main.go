package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/lawyerlabs/linchpin/docs"

	"github.com/lawyerlabs/linchpin/internal/ai"

	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/backupstatus"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/credentials"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/demo"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/email"

	secmiddleware "github.com/lawyerlabs/linchpin/internal/middleware"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/passkey"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tasks"

	"github.com/lawyerlabs/linchpin/internal/tenant"

	"github.com/lawyerlabs/linchpin/internal/webhooks"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

// Config holds the application configuration
type Config struct {
	Port           string
	DatabaseURL    string
	JWTSecret      string
	AccessExpiry   time.Duration
	RefreshExpiry  time.Duration
	AllowedOrigins []string
	DocumentsDir   string
	PasswordReset  PasswordResetConfig
	// ClientIP resolves client addresses; only proxies in TRUSTED_PROXY_CIDRS may set forwarding headers.
	ClientIP *auth.ClientIPResolver
	// Passkeys is the WebAuthn relying-party configuration; passkeys are off when RPID is empty.
	Passkeys passkey.Config
	// BackupStatusFile is the self-host backup status file; empty means backups are not reported.
	BackupStatusFile string
	// InstanceOperatorUserIDs lists the users who may administer instance-wide plugins. Empty means nobody.
	InstanceOperatorUserIDs []string
}

// PasswordResetConfig controls optional password reset token email delivery.
type PasswordResetConfig struct {
	BaseURL     string
	ExposeToken bool
	SMTPConfig  *email.SMTPConfig
}

const (
	passkeyRequestsPerMinute = 30.0
	passkeyBurst             = 10
)

var defaultDevelopmentOrigins = []string{"http://localhost:5173", "http://localhost:3000"}

const developmentJWTSecret = "development-only-insecure-jwt-secret" //nolint:gosec // Explicitly development-only fallback rejected in production mode.

type apiPool interface {
	Ping(ctx context.Context) error
	Close()
}

type apiHTTPServer interface {
	ListenAndServe() error
	Shutdown(ctx context.Context) error
}

type apiPluginLoader interface {
	LoadEnabledPlugins(ctx context.Context) error
}

type apiApplication struct {
	chatHistory  *ai.History
	handlers     *Handlers
	tokenService *auth.TokenService
	pluginLoader apiPluginLoader
}

type apiMainDeps struct {
	getenv           func(string) string
	loadConfig       func() *Config
	newPool          func(context.Context, string) (apiPool, error)
	buildApplication func(context.Context, *Config, apiPool) (*apiApplication, error)
	newServer        func(*Config, *apiApplication) apiHTTPServer
	signalNotify     func(chan<- os.Signal, ...os.Signal)
}

// Version is the release semver, set at build time with
// -ldflags "-X main.Version=0.1.0". "dev" marks a build without a release version.
var Version = "dev"

// pluginHostVersion maps the build Version to the semver used for plugin
// min_app_version checks. It returns "" (host version unknown) for dev builds,
// which makes releases that declare min_app_version fail closed.
func pluginHostVersion(version string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" || version == "dev" {
		return ""
	}
	return version
}

// resolveHostVersion returns the app version used for plugin min_app_version checks. A stable
// release promotes the tested RC image by digest, so the binary still carries its RC build version.
// The operator's LINCHPIN_VERSION may then name that stable release, but only when it is the same
// core as an RC build. Any other release value is rejected and the build version is kept, which
// fails closed for min_app_version.
func resolveHostVersion(build, release string) (string, error) {
	host := pluginHostVersion(build)
	release = strings.TrimSpace(release)
	if release == "" {
		return host, nil
	}
	if release == host {
		return host, nil
	}
	if !strings.Contains(host, "-rc.") || !strings.HasPrefix(host, release+"-rc.") || !isStableCoreSemver(release) {
		return host, fmt.Errorf("LINCHPIN_VERSION %q does not identify the release of build %q", release, build)
	}
	return release, nil
}

// isStableCoreSemver reports whether s is a bare X.Y.Z with decimal numbers.
func isStableCoreSemver(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// newInstalledDemoResetService keeps the seam's original signature while resetting each firm with the installed modules.
func newInstalledDemoResetService(ctx context.Context, pool *pgxpool.Pool, seedScript demo.SeedScriptFunc) (*demo.ResetService, error) {
	return demo.NewResetServiceWithModules(ctx, pool, seedScript, modules.Installed)
}

var (
	newDemoStatusReader = demo.NewStatusReader
	newDemoResetService = newInstalledDemoResetService
	mainDepsProvider    = defaultAPIMainDeps
	apiMainExit         = os.Exit
	configFatalExit     = os.Exit
)

// healthCheck returns the API health status.
// @Summary Health check
// @Description Return OK when the API process is accepting requests
// @Tags System
// @Produce plain
// @Success 200 {string} string "OK"
// @Router /health [get]
func healthCheck(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte("OK"))
}

func main() {
	if err := runAPI(context.Background(), mainDepsProvider()); err != nil {
		log.WithLevel(zerolog.FatalLevel).Err(err).Msg("API failed")
		apiMainExit(1)
	}
}

func configFatal(err error, message string) {
	log.WithLevel(zerolog.FatalLevel).Err(err).Msg(message)
	configFatalExit(1)
}

// requestTimeout bounds each handler. writeTimeout must exceed it: when the server's write
// deadline passes first, a handler that finishes in time still has its response dropped and the
// client sees an empty reply.
const (
	requestTimeout = 30 * time.Second
	writeTimeout   = requestTimeout + 5*time.Second
)

func defaultAPIMainDeps() apiMainDeps {
	return apiMainDeps{
		getenv:     os.Getenv,
		loadConfig: loadConfig,
		newPool: func(ctx context.Context, databaseURL string) (apiPool, error) {
			return pgxpool.New(ctx, databaseURL)
		},
		buildApplication: buildProductionAPIApplication,
		newServer: func(cfg *Config, app *apiApplication) apiHTTPServer {
			return &http.Server{
				Addr:         ":" + cfg.Port,
				Handler:      setupRouter(cfg, app.handlers, app.tokenService),
				ReadTimeout:  15 * time.Second,
				WriteTimeout: writeTimeout,
				IdleTimeout:  60 * time.Second,
			}
		},
		signalNotify: signal.Notify,
	}
}

func runAPI(ctx context.Context, deps apiMainDeps) error {
	// Configure logging
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})

	// Set log level from environment (default: info)
	// Valid levels: trace, debug, info, warn, error, fatal, panic
	logLevel := deps.getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}
	level, err := zerolog.ParseLevel(logLevel)
	if err != nil {
		log.Warn().Str("level", logLevel).Msg("Invalid LOG_LEVEL, defaulting to info")
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)
	log.Info().Str("level", level.String()).Msg("Log level configured")
	log.Info().Str("version", Version).Msg("Linchpin API version")

	// Load configuration
	cfg := deps.loadConfig()

	// Connect to database
	pool, err := deps.newPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}
	log.Info().Msg("Connected to database")

	app, err := deps.buildApplication(ctx, cfg, pool)
	if err != nil {
		return err
	}

	if app.chatHistory != nil {
		cleanupCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go app.chatHistory.Cleanup(cleanupCtx)
	}
	// Load enabled plugins on startup
	if err := app.pluginLoader.LoadEnabledPlugins(ctx); err != nil {
		log.Warn().Err(err).Msg("Failed to load some plugins")
	}

	if app.handlers != nil && app.handlers.licensing != nil {
		heartbeatCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(5 * time.Minute)
			defer ticker.Stop()
			for {
				if err := app.handlers.licensing.RefreshEnabled(heartbeatCtx); err != nil && heartbeatCtx.Err() == nil {
					log.Warn().Err(err).Msg("Module license refresh failed")
				}
				select {
				case <-heartbeatCtx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
		defer func() { cancel(); <-done }()
	}
	stopJobs := startModuleJobs(ctx, app.handlers)
	defer stopJobs()
	srv := deps.newServer(cfg, app)
	sigChan := make(chan os.Signal, 1)
	deps.signalNotify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigChan)

	log.Info().Str("port", cfg.Port).Msg("Starting server")
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	select {
	case err := <-serveErr:
		if err != http.ErrServerClosed {
			return fmt.Errorf("server failed: %w", err)
		}
	case <-sigChan:
		log.Info().Msg("Draining requests and outgoing deliveries")
		stopJobs()
		err := srv.Shutdown(context.Background())
		if err != nil {
			return fmt.Errorf("server shutdown failed: %w", err)
		}
		if err := <-serveErr; err != http.ErrServerClosed {
			return fmt.Errorf("server failed during shutdown: %w", err)
		}
	}
	if app.handlers != nil && app.handlers.webhookService != nil {
		app.handlers.webhookService.WaitForDeliveries()
	}
	return nil
}

func buildProductionAPIApplication(ctx context.Context, cfg *Config, pool apiPool) (*apiApplication, error) {
	pgxPool, ok := pool.(*pgxpool.Pool)
	if !ok {
		return nil, fmt.Errorf("production API requires a pgx pool")
	}

	if err := modules.Guard(ctx, pgxPool); err != nil {
		return nil, err
	}
	if err := modules.CheckTenants(ctx, pgxPool); err != nil {
		return nil, err
	}
	return buildInstalledAPIApplication(ctx, cfg, pgxPool)
}

// applyPluginHostVersion sets the plugin host version from the resolved build/release value and
// returns the version applied ("" when unknown). A rejected LINCHPIN_VERSION is logged but the
// build fallback still applies.
func applyPluginHostVersion(svc *plugin.Service, build, release string) string {
	hostVersion, err := resolveHostVersion(build, release)
	if err != nil {
		log.Warn().Err(err).Str("build_version", build).Msg("Ignoring LINCHPIN_VERSION for plugin min_app_version checks")
	}
	if hostVersion == "" {
		return ""
	}
	if _, err := svc.WithHostVersion(hostVersion); err != nil {
		log.Warn().Err(err).Str("version", hostVersion).Msg("Host version is not semver; plugin min_app_version checks treat the host version as unknown")
		return ""
	}
	log.Info().Str("build_version", build).Str("host_version", hostVersion).Msg("Plugin min_app_version host version applied")
	return hostVersion
}

func buildInstalledAPIApplication(ctx context.Context, cfg *Config, pgxPool *pgxpool.Pool) (*apiApplication, error) {
	documentStore, err := documents.NewLocalStore(cfg.DocumentsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize document storage: %w", err)
	}
	demoStatusReader, err := newDemoStatusReader(pgxPool)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize demo status reader: %w", err)
	}
	demoResetService, err := newDemoResetService(ctx, pgxPool, demo.SeedSQLForUsers)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize demo reset service: %w", err)
	}

	licensing, err := modules.OpenLicensing(ctx, pgxPool)
	if err != nil {
		return nil, err
	}
	tokenService := auth.NewTokenService(cfg.JWTSecret, cfg.AccessExpiry, cfg.RefreshExpiry)
	refreshSessionService := auth.NewRefreshSessionService(pgxPool)
	passwordResetService := auth.NewPasswordResetService(pgxPool)
	securityAuditService := auth.NewSecurityAuditService(pgxPool)
	apiTokenService := apitoken.NewService(pgxPool)
	tokenService.SetAPITokenValidator(apiTokenService)
	masterKeys, err := credentials.LoadMasterKeysFromEnv()
	if err != nil {
		return nil, fmt.Errorf("failed to load credential master key: %w", err)
	}
	if masterKeys == nil {
		log.Warn().Msg(credentials.EnvMasterKey + " is not set: provider keys and features that need them are unavailable")
	}
	credentialService := credentials.NewService(pgxPool, masterKeys)
	tenantService := tenant.NewServiceWithRepository(tenant.NewRepository(pgxPool).WithModules(modules.Installed))
	contactsService := contacts.NewService(pgxPool)
	emailService := email.NewService(pgxPool).WithSealer(optionalSealer(credentialService))
	pluginService := plugin.NewService(pgxPool, "./plugins")
	applyPluginHostVersion(pluginService, Version, os.Getenv("LINCHPIN_VERSION"))
	webhookService := webhooks.NewService(pgxPool)
	webhookService.RegisterPluginHooks(pluginService.GetHookRegistry())

	// AI agent: each chat turn runs on the client built from the tenant's assignment (see handlers_ai.go).
	aiAgentInstance := ai.NewAgentWithLogger(nil, log.Logger)

	taskDB, err := database.NewGormDBFromPool(ctx, pgxPool)
	if err != nil {
		return nil, err
	}
	taskRepo := tasks.New(taskDB)
	tokenService.SetAgentTokenValidator(taskRepo)
	var passkeyService *passkey.Service
	if cfg.Passkeys.Enabled() {
		if passkeyService, err = passkey.NewService(cfg.Passkeys, passkey.NewGORMRepository(taskDB)); err != nil {
			return nil, err
		}
	}
	// Chat history tables come from the assistant module's migrations (ADR-012).
	var chatHistory *ai.History
	if _, ok := modules.Installed[aiModuleID]; ok {
		chatHistory = &ai.History{DB: taskDB}
	}
	// Create handlers
	handlers := &Handlers{config: cfg, chatHistory: chatHistory, licensing: licensing, unlock: licensing.Unlock(), moduleDB: taskDB,
		agentMembers:             tenant.NewGORMRepository(taskDB),
		taskRepo:                 taskRepo,
		taskSearch:               taskRepo,
		tokenService:             tokenService,
		passkeyService:           passkeyService,
		refreshSessionService:    refreshSessionService,
		passwordResetService:     passwordResetService,
		passwordResetExposeToken: cfg.PasswordReset.ExposeToken,
		passwordResetBaseURL:     cfg.PasswordReset.BaseURL,
		passwordResetSMTPConfig:  cfg.PasswordReset.SMTPConfig,
		passwordResetMailer:      &email.DefaultMailSender{},
		loginAttemptLimiter:      auth.DefaultLoginAttemptLimiter(),
		clientIP:                 cfg.ClientIP,
		securityAuditService:     securityAuditService,
		apiTokenService:          apiTokenService,
		credentialService:        credentialService,
		tenantService:            tenantService,
		allowedOrigins:           cfg.AllowedOrigins,
		contactsService:          contactsService,
		draftCompleter:           workspaceDraftResolver(credentialService),
		chatLLM:                  chatLLMResolver(credentialService),
		agentDocumentStore:       documentStore,
		workspaceFiles:           documents.NewWorkspaceFiles(taskDB, documentStore),
		emailService:             emailService,
		pluginService:            pluginService,
		webhookService:           webhookService,
		demoResetService:         demoResetService,
		demoStatusReader:         demoStatusReader,
		aiAgent:                  aiAgentInstance,
		backupStatus:             backupstatus.NewReader(cfg.BackupStatusFile),
	}

	return &apiApplication{
		handlers:     handlers,
		tokenService: tokenService,
		chatHistory:  handlers.chatHistory,
		pluginLoader: pluginService,
	}, nil
}

func loadConfig() *Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		configFatal(nil, "DATABASE_URL environment variable required")
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	production := isProductionEnvironment()
	resolvedJWTSecret, err := resolveJWTSecret(jwtSecret, production)
	if err != nil {
		configFatal(err, "Invalid JWT_SECRET configuration")
	}
	if strings.TrimSpace(jwtSecret) == "" {
		log.Warn().Msg("Using development-only JWT_SECRET; set JWT_SECRET for shared or production deployments")
	}

	// ALLOWED_ORIGINS supports comma-separated list of origins
	// Example: "https://app.example.com,https://admin.example.com"
	origins := os.Getenv("ALLOWED_ORIGINS")
	allowedOrigins, err := resolveAllowedOrigins(origins, production)
	if err != nil {
		configFatal(err, "Invalid ALLOWED_ORIGINS configuration")
	}
	log.Info().Strs("allowed_origins", allowedOrigins).Msg("CORS configuration")

	documentsDir := os.Getenv("DOCUMENTS_DIR")
	if documentsDir == "" {
		documentsDir = "./data/documents"
	}

	clientIP, err := auth.NewClientIPResolver(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		configFatal(err, "Invalid TRUSTED_PROXY_CIDRS configuration")
	}

	passkeys, err := passkey.ConfigFromEnv(os.Getenv, production)
	if err != nil {
		configFatal(err, "Invalid WEBAUTHN_RP_ID / WEBAUTHN_RP_ORIGINS configuration")
	}
	if passkeys.Enabled() {
		log.Info().Str("rp_id", passkeys.RPID).Strs("origins", passkeys.Origins).Msg("Passkeys enabled")
	}

	return &Config{
		Passkeys:       passkeys,
		Port:           port,
		DatabaseURL:    dbURL,
		JWTSecret:      resolvedJWTSecret,
		AccessExpiry:   15 * time.Minute,
		RefreshExpiry:  7 * 24 * time.Hour,
		AllowedOrigins: allowedOrigins,
		DocumentsDir:   documentsDir,
		ClientIP:       clientIP,
		// Read-only status written by the self-host backup service; unset on other installs.
		BackupStatusFile: strings.TrimSpace(os.Getenv("BACKUP_STATUS_FILE")),
		// Never inferred from firm roles: any user can create a firm and own it.
		InstanceOperatorUserIDs: parseInstanceOperatorUserIDs(os.Getenv("INSTANCE_OPERATOR_USER_IDS")),
		PasswordReset: PasswordResetConfig{
			BaseURL:     strings.TrimSpace(os.Getenv("PASSWORD_RESET_BASE_URL")),
			ExposeToken: os.Getenv("PASSWORD_RESET_EXPOSE_TOKEN") == "true",
			SMTPConfig:  email.LoadPasswordResetSMTPConfig(),
		},
	}
}

func isProductionEnvironment() bool {
	for _, key := range []string{"APP_ENV", "ENV", "GO_ENV"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(key)), "production") {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("RAILWAY_ENVIRONMENT")), "production")
}

func resolveJWTSecret(raw string, production bool) (string, error) {
	secret := strings.TrimSpace(raw)
	if secret == "" {
		if production {
			return "", errors.New("JWT_SECRET is required in production")
		}
		return developmentJWTSecret, nil
	}
	if production && len(secret) < 32 {
		return "", errors.New("JWT_SECRET must be at least 32 characters in production")
	}
	return secret, nil
}

func resolveAllowedOrigins(raw string, production bool) ([]string, error) {
	var origins []string
	for _, origin := range strings.Split(raw, ",") {
		origin = strings.TrimSpace(origin)
		if origin != "" {
			origins = append(origins, origin)
		}
	}
	if len(origins) == 0 {
		if production {
			return nil, errors.New("ALLOWED_ORIGINS is required in production")
		}
		return append([]string(nil), defaultDevelopmentOrigins...), nil
	}
	if production {
		return origins, nil
	}

	merged := append([]string(nil), defaultDevelopmentOrigins...)
	merged = append(merged, origins...)
	return merged, nil
}

func setupRouter(cfg *Config, h *Handlers, tokenService *auth.TokenService) *chi.Mux {
	h.config = cfg
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(func(next http.Handler) http.Handler {
		ordinary := middleware.Timeout(requestTimeout)(next)
		drafting := middleware.Timeout(aiChatWriteWindow)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if path, ok := strings.CutPrefix(req.URL.Path, "/api/v1/agent-work/"); ok && req.Method == http.MethodPost {
				if _, action, ok := strings.Cut(path, "/"); ok && action == "generate-draft" {
					drafting.ServeHTTP(w, req)
					return
				}
			}
			ordinary.ServeHTTP(w, req)
		})
	})

	// Security headers
	r.Use(secmiddleware.SecurityHeaders)

	// CORS - Configure allowed origins via ALLOWED_ORIGINS env var
	// If you see CORS errors, ensure your frontend origin is in ALLOWED_ORIGINS
	// Example: ALLOWED_ORIGINS="https://app.example.com,https://admin.example.com"
	corsDebug := os.Getenv("CORS_DEBUG") == "true"
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Tenant-ID"},
		ExposedHeaders:   []string{"Link", "X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset", "Retry-After"},
		AllowCredentials: true,
		MaxAge:           300,
		Debug:            corsDebug,
	}))

	// Rate limiting - disabled in demo mode for E2E testing, otherwise 100 requests/minute with burst 10
	if os.Getenv("DEMO_MODE") != "true" || demoPublic() {
		rateLimiter := auth.DefaultRateLimiter().WithClientIPResolver(cfg.ClientIP)
		r.Use(rateLimiter.Middleware)
	}

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		if h.licensing != nil {
			w.Header().Set("X-Linchpin-Workspace-Licensing", "true")
		}
		healthCheck(w, r)
	})

	// Demo endpoints (protected by secret key)
	r.Post("/api/demo/reset", h.DemoReset)
	r.Get("/api/demo/status", h.DemoStatus)

	// Swagger documentation
	r.Get("/swagger/*", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))

	// Anonymous passkey sign-in has its own per-IP budget, independent of the password limiter
	// and of DEMO_MODE, because begin writes a ceremony row.
	passkeyLimiter := auth.NewRateLimiter(passkeyRequestsPerMinute/60.0, passkeyBurst).WithClientIPResolver(cfg.ClientIP)

	// API routes
	r.Route("/api/v1", func(r chi.Router) {
		// Public routes
		r.Post("/auth/register", h.Register)
		r.Get("/auth/registration", h.RegistrationStatus)
		r.Post("/auth/login", h.Login)
		r.Post("/auth/refresh", h.RefreshToken)
		r.Post("/auth/logout", h.Logout)
		r.Post("/auth/password-reset/request", h.RequestPasswordReset)
		r.Post("/auth/password-reset/confirm", h.ResetPassword)
		r.With(passkeyLimiter.Middleware).Post("/auth/passkeys/login/begin", h.BeginPasskeyLogin)
		r.With(passkeyLimiter.Middleware).Post("/auth/passkeys/login/finish", h.FinishPasskeyLogin)

		// Public invitation endpoints (no auth required)
		r.Get("/invitations/{token}", h.GetInvitationByToken)
		r.Post("/invitations/accept", h.AcceptInvitation)

		r.Group(func(r chi.Router) {
			r.Use(tokenService.AgentRunnerMiddleware)
			registerAgentRunnerRoutes(r, h)
		})

		r.Group(func(r chi.Router) {
			r.Use(tokenService.AgentTaskMiddleware)
			registerAgentTaskRoutes(r, h)
		})

		// Authenticated routes
		r.Group(func(r chi.Router) {
			r.Use(tokenService.Middleware)

			// User routes
			r.Get("/me", h.GetCurrentUser)
			r.Put("/me", h.UpdateCurrentUser)
			r.Get("/me/tenants", h.ListMyTenants)
			r.Put("/auth/password", h.ChangePassword)
			r.Get("/auth/sessions", h.ListAuthSessions)
			r.Delete("/auth/sessions", h.RevokeAllAuthSessions)
			r.Delete("/auth/sessions/{sessionID}", h.RevokeAuthSession)
			r.Get("/auth/security-events", h.ListSecurityAuditEvents)
			r.Get("/me/passkeys", h.ListPasskeys)
			r.Post("/me/passkeys/register/begin", h.BeginPasskeyRegistration)
			r.Post("/me/passkeys/register/finish", h.FinishPasskeyRegistration)
			r.Delete("/me/passkeys/{passkeyID}", h.DeletePasskey)

			// Tenant management
			r.Post("/tenants", h.CreateTenant)

			// Admin routes (instance-level administration)
			r.Route("/admin", func(r chi.Router) {
				// Backups belong to the firm's own server, so its current owner or admin may read them.
				r.With(h.RequireTenantAdmin).Get("/backup-status", h.GetBackupStatus)
				// Reference data that firm admins need to review a plugin's requested permissions.
				r.With(h.requireInstanceOperatorOrTenantAdmin(cfg)).Get("/plugins/permissions", h.GetAllPermissions)

				// Registries and installs affect every firm on the instance.
				r.Group(func(r chi.Router) {
					r.Use(h.requireInstanceOperator(cfg))

					// Plugin Registries
					r.Get("/plugin-registries", h.ListPluginRegistries)
					r.Post("/plugin-registries", h.AddPluginRegistry)
					r.Delete("/plugin-registries/{id}", h.RemovePluginRegistry)
					r.Post("/plugin-registries/{id}/sync", h.SyncPluginRegistry)

					// Plugin Management
					r.Get("/plugins", h.ListPlugins)
					r.Get("/plugins/search", h.SearchPlugins)
					r.Post("/plugins/install", h.InstallPlugin)
					r.Get("/plugins/{id}", h.GetPlugin)
					r.Delete("/plugins/{id}", h.UninstallPlugin)
					r.Post("/plugins/{id}/enable", h.EnablePlugin)
					r.Post("/plugins/{id}/disable", h.DisablePlugin)
					r.Get("/plugins/{id}/runtime", h.GetPluginRuntimeStatus)
					r.Post("/plugins/{id}/runtime/restart", h.RestartPluginRuntime)
				})
			})

			// Tenant-scoped routes
			r.Route("/tenants/{tenantID}", func(r chi.Router) {
				r.Use(h.TenantContext)
				r.Use(h.RequireTenantWritePermission)

				// Unlock and activation routes check owner/admin and self-hosted state themselves, so they bypass the write table.
				r.Post("/modules/assistant/unlock/start", h.startUnlock)
				r.Post("/modules/assistant/unlock/confirm", h.confirmUnlock)
				r.Post("/modules/{moduleID}/activate", h.activateModule)
				registerModuleRoutes(r, h)
				registerTaskRoutes(r, h)
				registerAgentMemberRoutes(r, h)
				r.Get("/files", h.ListWorkspaceFiles)
				r.Post("/files", h.UploadWorkspaceFile)
				r.Get("/files/{fileID}/download", h.DownloadWorkspaceFile)
				r.Post("/files/{fileID}/shares", h.ShareWorkspaceFile)
				r.Delete("/files/{fileID}/shares/{scope}/{scopeID}", h.UnshareWorkspaceFile)
				r.Route("/ai", func(r chi.Router) {
					r.Use(h.requireAIEnabled)
					r.With(h.RequireTenantPermission(canViewReportsRule)).Post("/chat", h.AIChat)
				})
				r.Get("/search", h.Search)

				// Onboarding
				r.Post("/complete-onboarding", h.CompleteOnboarding)
				r.Get("/api-tokens", h.ListAPITokens)
				r.Post("/api-tokens", h.CreateAPIToken)
				r.Delete("/api-tokens/{tokenID}", h.RevokeAPIToken)
				r.Get("/credentials", h.ListCredentials)
				r.Put("/credentials/{provider}", h.PutCredentials)
				r.Delete("/credentials/{provider}", h.DeleteCredentials)
				r.Put("/credentials/{provider}/acknowledgement", h.AcknowledgeProvider)
				r.Delete("/credentials/{provider}/acknowledgement", h.WithdrawProviderAcknowledgement)
				r.Post("/credentials/{provider}/test", h.TestCredentials)
				r.Post("/credentials/openrouter/connect/start", h.StartOpenRouterConnect)
				r.Post("/credentials/openrouter/connect/complete", h.CompleteOpenRouterConnect)
				r.Get("/agent-models", h.ListAgentModels)
				r.Put("/agent-models/{agentID}", h.PutAgentModel)
				r.Delete("/agent-models/{agentID}", h.DeleteAgentModel)

				// Contacts
				r.Get("/contacts", h.ListContacts)
				r.Post("/contacts", h.CreateContact)
				r.Post("/contacts/import", h.ImportContacts)
				r.Get("/contacts/{contactID}/matters", h.ListMatters)
				r.Post("/contacts/{contactID}/matters", h.CreateMatter)
				r.Get("/matters", h.ListWorkspaceMatters)
				r.Put("/matters/{matterID}/metadata", h.SetMatterMetadata)
				r.Get("/matters/{matterID}", h.GetMatter)
				r.Get("/matters/{matterID}/access", h.GetMatterAccess)
				r.Put("/matters/{matterID}/access", h.SetMatterAccess)
				r.Get("/contacts/{contactID}", h.GetContact)
				r.Put("/contacts/{contactID}", h.UpdateContact)
				r.Delete("/contacts/{contactID}", h.DeleteContact)

				// User Management
				r.Get("/users", h.ListTenantUsers)
				r.Delete("/users/{userID}", h.RemoveTenantUser)
				r.Put("/users/{userID}/role", h.UpdateTenantUserRole)
				r.Put("/users/{userID}/status", h.UpdateTenantUserStatus)
				r.Get("/users/{userID}/sessions", h.ListTenantUserAuthSessions)
				r.Delete("/users/{userID}/sessions", h.RevokeTenantUserAuthSessions)
				r.Delete("/users/{userID}/sessions/{sessionID}", h.RevokeTenantUserAuthSession)
				r.Get("/users/{userID}/api-tokens", h.ListTenantUserAPITokens)
				r.Delete("/users/{userID}/api-tokens/{tokenID}", h.RevokeTenantUserAPIToken)
				r.Get("/users/{userID}/security-events", h.ListTenantUserSecurityAuditEvents)
				r.Get("/audit-events", h.ListTenantAuditEvents)

				// Invitations
				r.Get("/invitations", h.ListInvitations)
				r.Post("/invitations", h.CreateInvitation)
				r.Delete("/invitations/{invitationID}", h.RevokeInvitation)

				// Email settings
				r.With(h.RequireTenantPermission(canManageSettings)).Get("/settings/smtp", h.GetSMTPConfig)
				r.With(h.RequireTenantPermission(canManageSettings)).Put("/settings/smtp", h.UpdateSMTPConfig)
				r.With(h.RequireTenantPermission(canManageSettings)).Post("/settings/smtp/test", h.TestSMTP)
				r.With(h.RequireTenantPermission(canManageSettings)).Get("/email-log", h.GetEmailLog)

				// Tenant plugins
				r.Get("/plugins", h.ListTenantPlugins)
				r.With(h.RequireTenantPermission(canManageSettings)).Post("/plugins/{pluginID}/enable", h.EnableTenantPlugin)
				r.With(h.RequireTenantPermission(canManageSettings)).Post("/plugins/{pluginID}/disable", h.DisableTenantPlugin)
				r.With(h.RequireTenantPermission(canManageSettings)).Get("/plugins/{pluginID}/settings", h.GetTenantPluginSettings)
				r.With(h.RequireTenantPermission(canManageSettings)).Put("/plugins/{pluginID}/settings", h.UpdateTenantPluginSettings)
				r.Get("/plugins/{pluginID}/runtime/*", h.InvokeTenantPluginRoute)
				r.Post("/plugins/{pluginID}/runtime/*", h.InvokeTenantPluginRoute)
				r.Put("/plugins/{pluginID}/runtime/*", h.InvokeTenantPluginRoute)
				r.Patch("/plugins/{pluginID}/runtime/*", h.InvokeTenantPluginRoute)
				r.Delete("/plugins/{pluginID}/runtime/*", h.InvokeTenantPluginRoute)
			})

			// Register exact tenant management routes after the tenant-scoped
			// subrouter so /tenants/{tenantID} is not shadowed by child routes.
			r.Get("/tenants/{tenantID}", h.GetTenant)
			r.Put("/tenants/{tenantID}", h.UpdateTenant)
		})
	})
	return r
}

// optionalSealer leaves the email service without a sealer when no master key is set, so saving an SMTP password fails clearly.
func optionalSealer(c *credentials.Service) email.Sealer {
	if !c.Configured() {
		return nil
	}
	return c
}
