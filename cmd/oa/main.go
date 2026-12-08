package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type cliApp struct {
	stdout io.Writer
	stderr io.Writer
}

var exitProcess = os.Exit

func main() {
	app := &cliApp{
		stdout: os.Stdout,
		stderr: os.Stderr,
	}

	if err := app.run(context.Background(), os.Args[1:]); err != nil {
		_, _ = fmt.Fprintf(app.stderr, "Error: %v\n", err)
		exitProcess(1)
	}
}

func (a *cliApp) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		a.printUsage()
		return nil
	}

	switch args[0] {
	case "health":
		return a.runHealth(ctx, args[1:])
	case "ops":
		return a.runOps(ctx, args[1:])
	case "demo":
		return a.runDemo(ctx, args[1:])
	case "auth":
		return a.runAuth(ctx, args[1:])
	case "tenant", "tenants":
		return a.runTenant(ctx, args[1:])
	case "users":
		return a.runUsers(ctx, args[1:])
	case "invitations":
		return a.runInvitations(ctx, args[1:])
	case "plugins":
		return a.runPlugins(ctx, args[1:])
	case "admin":
		return a.runAdmin(ctx, args[1:])
	case "tokens":
		return a.runTokens(ctx, args[1:])
	case "agent":
		return a.runAgent(ctx, args[1:])
	case "tasks":
		return a.runTasks(ctx, args[1:])
	case "matters":
		return a.runMatters(ctx, args[1:])
	case "search":
		return a.runSearch(ctx, args[1:])
	case "contacts":
		return a.runContacts(ctx, args[1:])
	case "email":
		return a.runEmail(ctx, args[1:])
	case "tax-codes":
		return a.runTaxCodes(ctx, args[1:])
	case "files":
		return a.runFiles(ctx, args[1:])
	case "help", "--help", "-h":
		a.printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func (a *cliApp) printUsage() {
	_, _ = fmt.Fprintln(a.stdout, "Linchpin CLI")
	_, _ = fmt.Fprintln(a.stdout, "")
	_, _ = fmt.Fprintln(a.stdout, "Commands:")
	_, _ = fmt.Fprintln(a.stdout, "  help                      Show CLI usage")
	_, _ = fmt.Fprintln(a.stdout, "  health                    Check API health")
	_, _ = fmt.Fprintln(a.stdout, "  ops backup create         Run a PostgreSQL backup")
	_, _ = fmt.Fprintln(a.stdout, "  ops backup health         Check backup freshness and checksum")
	_, _ = fmt.Fprintln(a.stdout, "  ops backup offsite-sync   Sync backup dumps to offsite storage")
	_, _ = fmt.Fprintln(a.stdout, "  ops backup restore-drill  Restore a backup into a drill database")
	_, _ = fmt.Fprintln(a.stdout, "  ops backup schedule-systemd Generate systemd backup timers")
	_, _ = fmt.Fprintln(a.stdout, "  demo status               Show demo data status")
	_, _ = fmt.Fprintln(a.stdout, "  demo reset                Reset demo data")
	_, _ = fmt.Fprintln(a.stdout, "  auth register             Register a user")
	_, _ = fmt.Fprintln(a.stdout, "  auth registration-status  Show whether self-service sign-up is open")
	_, _ = fmt.Fprintln(a.stdout, "  auth login                Log in and print JWT tokens")
	_, _ = fmt.Fprintln(a.stdout, "  auth init                 Bootstrap and store a tenant-scoped API token")
	_, _ = fmt.Fprintln(a.stdout, "  auth refresh              Exchange a refresh token for an access token")
	_, _ = fmt.Fprintln(a.stdout, "  auth request-password-reset Request password reset instructions")
	_, _ = fmt.Fprintln(a.stdout, "  auth reset-password       Reset a password with a one-time token")
	_, _ = fmt.Fprintln(a.stdout, "  auth sessions             List refresh token sessions")
	_, _ = fmt.Fprintln(a.stdout, "  auth security-events      List auth security audit events")
	_, _ = fmt.Fprintln(a.stdout, "  auth revoke-session       Revoke a refresh token session by id")
	_, _ = fmt.Fprintln(a.stdout, "  auth revoke-all-sessions  Revoke all refresh token sessions")
	_, _ = fmt.Fprintln(a.stdout, "  auth change-password      Change the current user's password")
	_, _ = fmt.Fprintln(a.stdout, "  auth tenants              List tenants for the current token")
	_, _ = fmt.Fprintln(a.stdout, "  auth status               Show current CLI auth status")
	_, _ = fmt.Fprintln(a.stdout, "  auth update-profile       Update your name, phone, jurisdiction and license")
	_, _ = fmt.Fprintln(a.stdout, "  auth logout               Revoke a refresh token and remove local CLI config")
	_, _ = fmt.Fprintln(a.stdout, "  tenant get                Show tenant details")
	_, _ = fmt.Fprintln(a.stdout, "  tenant create             Create a tenant")
	_, _ = fmt.Fprintln(a.stdout, "  tenant update             Update tenant settings")
	_, _ = fmt.Fprintln(a.stdout, "  tenant complete-onboarding  Mark onboarding complete")
	_, _ = fmt.Fprintln(a.stdout, "  tenant audit-events       List tenant administration audit events")
	_, _ = fmt.Fprintln(a.stdout, "  users list                List tenant users")
	_, _ = fmt.Fprintln(a.stdout, "  users update-role         Update a tenant user role")
	_, _ = fmt.Fprintln(a.stdout, "  users set-status          Suspend or restore tenant user access")
	_, _ = fmt.Fprintln(a.stdout, "  users sessions            List tenant user refresh sessions")
	_, _ = fmt.Fprintln(a.stdout, "  users api-tokens          List tenant user API tokens")
	_, _ = fmt.Fprintln(a.stdout, "  users security-events     List tenant user auth security events")
	_, _ = fmt.Fprintln(a.stdout, "  users revoke-session      Revoke a tenant user refresh session")
	_, _ = fmt.Fprintln(a.stdout, "  users revoke-all-sessions Revoke all tenant user refresh sessions")
	_, _ = fmt.Fprintln(a.stdout, "  users revoke-api-token    Revoke a tenant user API token")
	_, _ = fmt.Fprintln(a.stdout, "  users remove              Remove a tenant user")
	_, _ = fmt.Fprintln(a.stdout, "  invitations list          List pending tenant invitations")
	_, _ = fmt.Fprintln(a.stdout, "  invitations create        Invite a user")
	_, _ = fmt.Fprintln(a.stdout, "  invitations revoke        Revoke a pending invitation")
	_, _ = fmt.Fprintln(a.stdout, "  invitations get           Show public invitation details")
	_, _ = fmt.Fprintln(a.stdout, "  invitations accept        Accept an invitation token")
	_, _ = fmt.Fprintln(a.stdout, "  plugins list              List tenant plugins")
	_, _ = fmt.Fprintln(a.stdout, "  plugins enable            Enable a tenant plugin")
	_, _ = fmt.Fprintln(a.stdout, "  plugins disable           Disable a tenant plugin")
	_, _ = fmt.Fprintln(a.stdout, "  plugins runtime invoke    Invoke a tenant plugin runtime route")
	_, _ = fmt.Fprintln(a.stdout, "  plugins settings get      Show tenant plugin settings")
	_, _ = fmt.Fprintln(a.stdout, "  plugins settings update   Update tenant plugin settings")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins list        List installed plugins")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins search      Search plugin repositories")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins get         Show an installed plugin")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins install     Install a plugin from a repository")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins permissions List plugin permission names")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins enable      Enable an installed plugin")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins disable     Disable an installed plugin")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins runtime status  Show plugin runtime status")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins runtime restart Restart plugin package runtime")
	_, _ = fmt.Fprintln(a.stdout, "  admin plugins uninstall   Uninstall a plugin")
	_, _ = fmt.Fprintln(a.stdout, "  admin backup status       Show self-hosted backup health")
	_, _ = fmt.Fprintln(a.stdout, "  admin registries list     List plugin registries")
	_, _ = fmt.Fprintln(a.stdout, "  admin registries create   Add a plugin registry")
	_, _ = fmt.Fprintln(a.stdout, "  admin registries delete   Remove a plugin registry")
	_, _ = fmt.Fprintln(a.stdout, "  admin registries sync     Sync a plugin registry")
	_, _ = fmt.Fprintln(a.stdout, "  tokens list               List API tokens for the configured tenant")
	_, _ = fmt.Fprintln(a.stdout, "  tokens create             Create another API token")
	_, _ = fmt.Fprintln(a.stdout, "  tokens revoke             Revoke an API token by id")
	_, _ = fmt.Fprintln(a.stdout, "  matters workspace         List accessible matter summaries")
	_, _ = fmt.Fprintln(a.stdout, "  matters set-metadata      Update matter workspace fields")
	_, _ = fmt.Fprintln(a.stdout, "  matters create-sample     Create the firm's sample client and matter")
	_, _ = fmt.Fprintln(a.stdout, "  matters list              List a client’s matters")
	_, _ = fmt.Fprintln(a.stdout, "  matters create            Create a client matter")
	_, _ = fmt.Fprintln(a.stdout, "  agent list                List workspace agent members")
	_, _ = fmt.Fprintln(a.stdout, "  agent create              Create a non-login agent member")
	_, _ = fmt.Fprintln(a.stdout, "  agent rename              Rename an agent member")
	_, _ = fmt.Fprintln(a.stdout, "  agent revoke              Revoke an agent membership")
	_, _ = fmt.Fprintln(a.stdout, "  agent credentials         List an agent's runner credentials")
	_, _ = fmt.Fprintln(a.stdout, "  agent issue-credential    Issue a runner credential and print its one-time secret")
	_, _ = fmt.Fprintln(a.stdout, "  agent revoke-credential   Revoke a runner credential")
	_, _ = fmt.Fprintln(a.stdout, "  agent run                 Poll for assigned work and submit drafts for human review")
	_, _ = fmt.Fprintln(a.stdout, "  agent runs                List recent runs for an agent")
	_, _ = fmt.Fprintln(a.stdout, "  agent pause               Set the workspace pause switch")
	_, _ = fmt.Fprintln(a.stdout, "  tasks <command>           Manage workflow boards, tasks and personal deadlines")
	_, _ = fmt.Fprintln(a.stdout, "  matters get               Show a matter")
	_, _ = fmt.Fprintln(a.stdout, "  matters access            Show sharing and named grants")
	_, _ = fmt.Fprintln(a.stdout, "  matters set-access        Replace sharing and named grants")
	_, _ = fmt.Fprintln(a.stdout, "  search                    Search the workspace (JSON)")
	_, _ = fmt.Fprintln(a.stdout, "  contacts list             List contacts")
	_, _ = fmt.Fprintln(a.stdout, "  contacts create           Create a contact")
	_, _ = fmt.Fprintln(a.stdout, "  contacts get              Show one contact")
	_, _ = fmt.Fprintln(a.stdout, "  contacts update           Update a contact")
	_, _ = fmt.Fprintln(a.stdout, "  contacts delete           Delete a contact")
	_, _ = fmt.Fprintln(a.stdout, "  contacts import           Import contacts from CSV")
	_, _ = fmt.Fprintln(a.stdout, "  email smtp get            Show SMTP email settings")
	_, _ = fmt.Fprintln(a.stdout, "  email smtp update         Update SMTP email settings")
	_, _ = fmt.Fprintln(a.stdout, "  email smtp test           Send a test email")
	_, _ = fmt.Fprintln(a.stdout, "  email log                 List email delivery log entries")
	_, _ = fmt.Fprintln(a.stdout, "  files list                List accessible workspace files")
	_, _ = fmt.Fprintln(a.stdout, "  files upload              Upload a file to a matter or task")
	_, _ = fmt.Fprintln(a.stdout, "  files download            Write file bytes to standard output")
	_, _ = fmt.Fprintln(a.stdout, "  files unshare             Remove an additional destination")
	_, _ = fmt.Fprintln(a.stdout, "  files share               Confirm an additional destination for a file")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes list    List tax codes")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes defaults    List account and contact defaults")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes create    Create a tax code")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes update    Update a tax code")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes set-account-default    Set or clear an account default")
	_, _ = fmt.Fprintln(a.stdout, "  tax-codes set-contact-default    Set or clear a contact default")
	_, _ = fmt.Fprintln(a.stdout, "")
	_, _ = fmt.Fprintln(a.stdout, "Environment overrides:")
	_, _ = fmt.Fprintln(a.stdout, "  OA_BASE_URL, OA_API_TOKEN, OA_TENANT_ID")
	_, _ = fmt.Fprintln(a.stdout, "  OA_SCRIPT_DIR for local operator scripts")
}

func (a *cliApp) runHealth(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := newAPIClient(*baseURL, "")
	status, err := client.health(ctx)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(a.stdout, strings.TrimSpace(status))
	return nil
}

func (a *cliApp) runOps(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("ops subcommand required")
	}

	switch args[0] {
	case "backup":
		return a.runOpsBackup(ctx, args[1:])
	default:
		return fmt.Errorf("unknown ops subcommand %q", args[0])
	}
}

func (a *cliApp) runOpsBackup(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("ops backup subcommand required")
	}

	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("ops backup create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		databaseURL := fs.String("database-url", "", "PostgreSQL connection URL")
		backupDir := fs.String("backup-dir", "", "Directory for generated backups")
		output := fs.String("output", "", "Exact backup file path")
		retentionDays := fs.String("retention-days", "", "Delete generated backups older than this many days")
		noRetention := fs.Bool("no-retention", false, "Disable retention cleanup")
		dryRun := fs.Bool("dry-run", false, "Print the planned backup without running pg_dump")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		scriptArgs := make([]string, 0, 12)
		scriptArgs = appendStringFlag(scriptArgs, "database-url", *databaseURL)
		scriptArgs = appendStringFlag(scriptArgs, "backup-dir", *backupDir)
		scriptArgs = appendStringFlag(scriptArgs, "output", *output)
		scriptArgs = appendStringFlag(scriptArgs, "retention-days", *retentionDays)
		scriptArgs = appendBoolFlag(scriptArgs, "no-retention", *noRetention)
		scriptArgs = appendBoolFlag(scriptArgs, "dry-run", *dryRun)
		return a.runOperatorScript(ctx, "db-backup.sh", scriptArgs)

	case "health":
		fs := flag.NewFlagSet("ops backup health", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		backupDir := fs.String("backup-dir", "", "Directory to scan for backups")
		backup := fs.String("backup", "", "Exact backup file to check")
		maxAgeHours := fs.String("max-age-hours", "", "Maximum acceptable backup age in hours")
		minSizeBytes := fs.String("min-size-bytes", "", "Minimum acceptable backup size in bytes")
		statusFile := fs.String("status-file", "", "Prometheus textfile metrics output path")
		allowMissingChecksum := fs.Bool("allow-missing-checksum", false, "Do not fail when FILE.sha256 is absent")
		dryRun := fs.Bool("dry-run", false, "Print the planned health check without inspecting files")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		scriptArgs := make([]string, 0, 14)
		scriptArgs = appendStringFlag(scriptArgs, "backup-dir", *backupDir)
		scriptArgs = appendStringFlag(scriptArgs, "backup", *backup)
		scriptArgs = appendStringFlag(scriptArgs, "max-age-hours", *maxAgeHours)
		scriptArgs = appendStringFlag(scriptArgs, "min-size-bytes", *minSizeBytes)
		scriptArgs = appendStringFlag(scriptArgs, "status-file", *statusFile)
		scriptArgs = appendBoolFlag(scriptArgs, "allow-missing-checksum", *allowMissingChecksum)
		scriptArgs = appendBoolFlag(scriptArgs, "dry-run", *dryRun)
		return a.runOperatorScript(ctx, "db-backup-health.sh", scriptArgs)

	case "offsite-sync":
		fs := flag.NewFlagSet("ops backup offsite-sync", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		backupDir := fs.String("backup-dir", "", "Directory to scan for backups")
		var backups stringListFlags
		fs.Var(&backups, "backup", "Exact backup file to sync; repeatable")
		s3URI := fs.String("s3-uri", "", "Destination S3 URI")
		rcloneRemote := fs.String("rclone-remote", "", "Destination rclone remote path")
		preflight := fs.Bool("preflight", false, "Validate destination/auth configuration without scanning backups or calling providers")
		dryRun := fs.Bool("dry-run", false, "Print planned uploads without calling aws or rclone")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		scriptArgs := make([]string, 0, 12+len(backups)*2)
		scriptArgs = appendStringFlag(scriptArgs, "backup-dir", *backupDir)
		scriptArgs = appendRepeatableStringFlag(scriptArgs, "backup", backups)
		scriptArgs = appendStringFlag(scriptArgs, "s3-uri", *s3URI)
		scriptArgs = appendStringFlag(scriptArgs, "rclone-remote", *rcloneRemote)
		scriptArgs = appendBoolFlag(scriptArgs, "preflight", *preflight)
		scriptArgs = appendBoolFlag(scriptArgs, "dry-run", *dryRun)
		return a.runOperatorScript(ctx, "db-backup-offsite-sync.sh", scriptArgs)

	case "restore-drill":
		fs := flag.NewFlagSet("ops backup restore-drill", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		backup := fs.String("backup", "", "Backup file to restore")
		restoreURL := fs.String("restore-url", "", "Target drill database URL")
		sourceURL := fs.String("source-url", "", "Source database URL used for safety comparison")
		statusFile := fs.String("status-file", "", "Prometheus textfile metrics output path")
		allowNonEmpty := fs.Bool("allow-non-empty", false, "Allow restoring into a non-empty drill database")
		skipChecksum := fs.Bool("skip-checksum", false, "Skip checksum verification when FILE.sha256 exists")
		preflight := fs.Bool("preflight", false, "Validate restore drill configuration without PostgreSQL commands")
		dryRun := fs.Bool("dry-run", false, "Validate and print the planned restore without pg_restore")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		scriptArgs := make([]string, 0, 14)
		scriptArgs = appendStringFlag(scriptArgs, "backup", *backup)
		scriptArgs = appendStringFlag(scriptArgs, "restore-url", *restoreURL)
		scriptArgs = appendStringFlag(scriptArgs, "source-url", *sourceURL)
		scriptArgs = appendStringFlag(scriptArgs, "status-file", *statusFile)
		scriptArgs = appendBoolFlag(scriptArgs, "allow-non-empty", *allowNonEmpty)
		scriptArgs = appendBoolFlag(scriptArgs, "skip-checksum", *skipChecksum)
		scriptArgs = appendBoolFlag(scriptArgs, "preflight", *preflight)
		scriptArgs = appendBoolFlag(scriptArgs, "dry-run", *dryRun)
		return a.runOperatorScript(ctx, "db-restore-drill.sh", scriptArgs)

	case "schedule-systemd":
		fs := flag.NewFlagSet("ops backup schedule-systemd", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		outputDir := fs.String("output-dir", "", "Directory for generated systemd unit files")
		scriptsDir := fs.String("scripts-dir", "", "Directory containing backup scripts")
		backupDir := fs.String("backup-dir", "", "Backup directory passed to backup scripts")
		statusDir := fs.String("status-dir", "", "Prometheus textfile metrics directory")
		envFile := fs.String("env-file", "", "systemd EnvironmentFile path")
		systemdUnitDir := fs.String("systemd-unit-dir", "", "Host systemd unit directory for the generated install helper")
		offsiteProvider := fs.String("offsite-provider", "", "Offsite credential template to generate: s3 or rclone")
		retentionDays := fs.String("retention-days", "", "Backup retention in days")
		maxAgeHours := fs.String("max-age-hours", "", "Maximum acceptable backup age in hours")
		backupCalendar := fs.String("backup-calendar", "", "systemd OnCalendar value for backups")
		offsiteCalendar := fs.String("offsite-calendar", "", "systemd OnCalendar value for offsite sync")
		healthCalendar := fs.String("health-calendar", "", "systemd OnCalendar value for backup health")
		restoreCalendar := fs.String("restore-calendar", "", "systemd OnCalendar value for restore drills")
		dryRun := fs.Bool("dry-run", false, "Print generated file paths without writing")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		scriptArgs := make([]string, 0, 24)
		scriptArgs = appendStringFlag(scriptArgs, "output-dir", *outputDir)
		scriptArgs = appendStringFlag(scriptArgs, "scripts-dir", *scriptsDir)
		scriptArgs = appendStringFlag(scriptArgs, "backup-dir", *backupDir)
		scriptArgs = appendStringFlag(scriptArgs, "status-dir", *statusDir)
		scriptArgs = appendStringFlag(scriptArgs, "env-file", *envFile)
		scriptArgs = appendStringFlag(scriptArgs, "systemd-unit-dir", *systemdUnitDir)
		scriptArgs = appendStringFlag(scriptArgs, "offsite-provider", *offsiteProvider)
		scriptArgs = appendStringFlag(scriptArgs, "retention-days", *retentionDays)
		scriptArgs = appendStringFlag(scriptArgs, "max-age-hours", *maxAgeHours)
		scriptArgs = appendStringFlag(scriptArgs, "backup-calendar", *backupCalendar)
		scriptArgs = appendStringFlag(scriptArgs, "offsite-calendar", *offsiteCalendar)
		scriptArgs = appendStringFlag(scriptArgs, "health-calendar", *healthCalendar)
		scriptArgs = appendStringFlag(scriptArgs, "restore-calendar", *restoreCalendar)
		scriptArgs = appendBoolFlag(scriptArgs, "dry-run", *dryRun)
		return a.runOperatorScript(ctx, "db-backup-systemd-schedule.sh", scriptArgs)

	default:
		return fmt.Errorf("unknown ops backup subcommand %q", args[0])
	}
}

func (a *cliApp) runOperatorScript(ctx context.Context, scriptName string, args []string) error {
	scriptPath, err := resolveOperatorScriptPath(scriptName)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, scriptPath, args...)
	cmd.Stdout = a.stdout
	cmd.Stderr = a.stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", filepath.Base(scriptPath), err)
	}
	return nil
}

func resolveOperatorScriptPath(scriptName string) (string, error) {
	if scriptDir := strings.TrimSpace(os.Getenv("OA_SCRIPT_DIR")); scriptDir != "" {
		return validateOperatorScriptPath(filepath.Join(scriptDir, scriptName))
	}

	if cwd, err := os.Getwd(); err == nil {
		for {
			candidate := filepath.Join(cwd, "scripts", scriptName)
			if path, err := validateOperatorScriptPath(candidate); err == nil {
				return path, nil
			}
			parent := filepath.Dir(cwd)
			if parent == cwd {
				break
			}
			cwd = parent
		}
	}

	return validateOperatorScriptPath(filepath.Join("scripts", scriptName))
}

func validateOperatorScriptPath(path string) (string, error) {
	info, err := os.Stat(path) // #nosec G703 -- operator scripts are local files resolved from the repository or explicit OA_SCRIPT_DIR.
	if err != nil {
		return "", fmt.Errorf("operator script not found: %s (set OA_SCRIPT_DIR to the scripts directory)", path)
	}
	if info.IsDir() {
		return "", fmt.Errorf("operator script path is a directory: %s", path)
	}
	return path, nil
}

func appendStringFlag(args []string, name, value string) []string {
	if strings.TrimSpace(value) == "" {
		return args
	}
	return append(args, "--"+name, strings.TrimSpace(value))
}

func appendRepeatableStringFlag(args []string, name string, values []string) []string {
	for _, value := range values {
		args = appendStringFlag(args, name, value)
	}
	return args
}

func appendBoolFlag(args []string, name string, value bool) []string {
	if !value {
		return args
	}
	return append(args, "--"+name)
}

func (a *cliApp) runDemo(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("demo subcommand required")
	}

	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("demo status", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		secret := fs.String("secret", "", "Demo reset/status secret")
		user := fs.Int("user", 0, "Demo user number")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *user <= 0 {
			return errors.New("user is required")
		}
		client := newAPIClient(*baseURL, "")
		payload, err := client.demoStatus(ctx, *user, *secret)
		if err != nil {
			return err
		}
		return printRawJSON(a.stdout, payload)

	case "reset":
		fs := flag.NewFlagSet("demo reset", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		secret := fs.String("secret", "", "Demo reset/status secret")
		user := fs.Int("user", 0, "Optional demo user number; omit for all users")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		client := newAPIClient(*baseURL, "")
		payload, err := client.demoReset(ctx, *user, *secret)
		if err != nil {
			return err
		}
		return printRawJSON(a.stdout, payload)

	default:
		return fmt.Errorf("unknown demo subcommand %q", args[0])
	}
}

func (a *cliApp) runAuth(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("auth subcommand required")
	}

	switch args[0] {
	case "register":
		fs := flag.NewFlagSet("auth register", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		email := fs.String("email", "", "User email")
		password := fs.String("password", "", "User password")
		passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin")
		name := fs.String("name", "", "User display name")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*email) == "" || strings.TrimSpace(*name) == "" {
			return errors.New("email and name are required")
		}
		passwordValue, err := resolvePassword(*password, *passwordStdin)
		if err != nil {
			return err
		}
		client := newAPIClient(*baseURL, "")
		user, err := client.register(ctx, strings.TrimSpace(*email), passwordValue, strings.TrimSpace(*name))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, user)
		}
		_, _ = fmt.Fprintf(a.stdout, "Registered %s <%s> (%s)\n", user.Name, user.Email, user.ID)
		return nil

	case "login":
		fs := flag.NewFlagSet("auth login", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		email := fs.String("email", "", "User email")
		password := fs.String("password", "", "User password")
		passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin")
		tenantID := fs.String("tenant-id", "", "Optional tenant id for access-token context")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*email) == "" {
			return errors.New("email is required")
		}
		passwordValue, err := resolvePassword(*password, *passwordStdin)
		if err != nil {
			return err
		}
		client := newAPIClient(*baseURL, "")
		resp, err := client.login(ctx, strings.TrimSpace(*email), passwordValue, strings.TrimSpace(*tenantID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, resp)
		}
		printLoginResponse(a.stdout, resp)
		return nil

	case "init":
		fs := flag.NewFlagSet("auth init", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		email := fs.String("email", "", "User email")
		password := fs.String("password", "", "User password")
		passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin")
		tenantSelector := fs.String("tenant", "", "Tenant id, slug, or name")
		tokenName := fs.String("token-name", "Linchpin CLI", "API token display name")
		expiresInDays := fs.Int("expires-in-days", 365, "Token lifetime in days (0 for no expiry)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		if strings.TrimSpace(*email) == "" {
			return errors.New("email is required")
		}

		passwordValue, err := resolvePassword(*password, *passwordStdin)
		if err != nil {
			return err
		}

		client := newAPIClient(*baseURL, "")
		loginResp, err := client.login(ctx, strings.TrimSpace(*email), passwordValue, "")
		if err != nil {
			return err
		}

		memberships, err := client.listMyTenants(ctx, loginResp.AccessToken)
		if err != nil {
			return err
		}
		membership, err := resolveTenantMembership(memberships, *tenantSelector)
		if err != nil {
			return err
		}

		createResp, err := client.createAPIToken(ctx, membership.Tenant.ID, &apitoken.CreateRequest{
			Name:      strings.TrimSpace(*tokenName),
			ExpiresAt: parseDaysToExpiry(*expiresInDays),
		}, loginResp.AccessToken)
		if err != nil {
			return err
		}

		cfg := &cliConfig{
			BaseURL:    normalizeBaseURL(*baseURL),
			TenantID:   membership.Tenant.ID,
			TenantName: membership.Tenant.Name,
			TenantSlug: membership.Tenant.Slug,
			APIToken:   createResp.Token,
		}
		if err := saveConfig(cfg); err != nil {
			return err
		}

		_, _ = fmt.Fprintf(a.stdout, "Stored API token for tenant %s (%s)\n", membership.Tenant.Name, membership.Tenant.ID)
		_, _ = fmt.Fprintf(a.stdout, "Token id: %s\n", createResp.APIToken.ID)
		_, _ = fmt.Fprintf(a.stdout, "Token preview: %s\n", tokenPreview(createResp.Token))
		return nil

	case "refresh":
		fs := flag.NewFlagSet("auth refresh", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		refreshToken := fs.String("refresh-token", "", "Refresh token")
		tenantID := fs.String("tenant-id", "", "Optional tenant id for access-token context")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*refreshToken) == "" {
			return errors.New("refresh-token is required")
		}
		client := newAPIClient(*baseURL, "")
		resp, err := client.refreshAccessToken(ctx, strings.TrimSpace(*refreshToken), strings.TrimSpace(*tenantID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, resp)
		}
		printLoginResponse(a.stdout, resp)
		return nil

	case "registration-status":
		fs := flag.NewFlagSet("auth registration-status", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		status, err := newAPIClient(*baseURL, "").registrationStatus(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, status)
		}
		switch {
		case status.FirstUser:
			_, _ = fmt.Fprintln(a.stdout, "Sign-up is open for the first (owner) account")
		case status.Open:
			_, _ = fmt.Fprintln(a.stdout, "Sign-up is open")
		default:
			_, _ = fmt.Fprintln(a.stdout, "Sign-up is closed")
		}
		return nil

	case "request-password-reset":
		fs := flag.NewFlagSet("auth request-password-reset", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		email := fs.String("email", "", "User email")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*email) == "" {
			return errors.New("email is required")
		}
		client := newAPIClient(*baseURL, "")
		resp, err := client.requestPasswordReset(ctx, strings.TrimSpace(*email))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, resp)
		}
		_, _ = fmt.Fprintln(a.stdout, "Password reset requested")
		if strings.TrimSpace(resp.ResetToken) != "" {
			_, _ = fmt.Fprintf(a.stdout, "Reset token: %s\n", resp.ResetToken)
		}
		if resp.ExpiresAt != nil {
			_, _ = fmt.Fprintf(a.stdout, "Expires at: %s\n", resp.ExpiresAt.Format(time.RFC3339))
		}
		return nil

	case "reset-password":
		fs := flag.NewFlagSet("auth reset-password", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		token := fs.String("token", "", "One-time password reset token")
		newPassword := fs.String("new-password", "", "New password")
		passwordStdin := fs.Bool("password-stdin", false, "Read new password from stdin")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*token) == "" {
			return errors.New("token is required")
		}
		newPasswordValue, err := resolvePassword(*newPassword, *passwordStdin)
		if err != nil {
			return err
		}
		client := newAPIClient(*baseURL, "")
		if err := client.resetPassword(ctx, strings.TrimSpace(*token), newPasswordValue); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, "Reset password and revoked refresh sessions")
		return nil

	case "tenants":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("auth tenants", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		memberships, err := client.listMyTenants(ctx, cfg.APIToken)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, memberships)
		}
		printTenantMembershipsTable(a.stdout, memberships)
		return nil

	case "sessions":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("auth sessions", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		includeInactive := fs.Bool("include-inactive", false, "Include revoked and expired sessions")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		sessions, err := client.listAuthSessions(ctx, *includeInactive, cfg.APIToken)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, sessions)
		}
		printRefreshSessions(a.stdout, sessions)
		return nil

	case "security-events":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("auth security-events", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		limit := fs.Int("limit", 50, "Maximum number of events to return")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		events, err := client.listSecurityAuditEvents(ctx, *limit, cfg.APIToken)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, events)
		}
		printSecurityAuditEvents(a.stdout, events)
		return nil

	case "revoke-session":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("auth revoke-session", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		sessionID := fs.String("id", "", "Refresh session id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*sessionID) == "" {
			return errors.New("id is required")
		}
		if err := client.revokeAuthSession(ctx, strings.TrimSpace(*sessionID), cfg.APIToken); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, "Revoked refresh session")
		return nil

	case "revoke-all-sessions":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}
		if err := client.revokeAllAuthSessions(ctx, cfg.APIToken); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, "Revoked all refresh sessions")
		return nil

	case "change-password":
		cfg, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("auth change-password", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		currentPassword := fs.String("current-password", "", "Current password")
		newPassword := fs.String("new-password", "", "New password")
		passwordsStdin := fs.Bool("passwords-stdin", false, "Read current and new password from stdin, one per line")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		currentValue, newValue, err := resolvePasswordPair(*currentPassword, *newPassword, *passwordsStdin)
		if err != nil {
			return err
		}
		if err := client.changePassword(ctx, currentValue, newValue, cfg.APIToken); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, "Changed password and revoked refresh sessions")
		return nil

	case "update-profile":
		_, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}
		fs := flag.NewFlagSet("auth update-profile", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		fs.String("name", "", "Display name")
		fs.String("phone", "", "Phone number")
		fs.String("jurisdiction", "", "Jurisdiction of practice, e.g. ON")
		fs.String("license-type", "", "License type: none, lawyer or paralegal")
		fs.String("license-number", "", "License number")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		body := map[string]string{}
		fs.Visit(func(f *flag.Flag) { body[strings.ReplaceAll(f.Name, "-", "_")] = f.Value.String() })
		if len(body) == 0 {
			return errors.New("at least one profile flag is required")
		}
		payload, err := client.requestRaw(ctx, http.MethodPut, "/api/v1/me", body, client.apiToken)
		if err != nil {
			return err
		}
		return printRawJSON(a.stdout, payload)

	case "status":
		cfg, err := loadRuntimeConfig()
		if err != nil {
			return err
		}
		if strings.TrimSpace(cfg.APIToken) == "" {
			return errors.New("no API token configured")
		}

		client := newAPIClient(cfg.BaseURL, cfg.APIToken)
		user, err := client.getCurrentUser(ctx)
		if err != nil {
			return err
		}

		_, _ = fmt.Fprintf(a.stdout, "Base URL: %s\n", cfg.BaseURL)
		_, _ = fmt.Fprintf(a.stdout, "Tenant: %s (%s)\n", cfg.TenantName, cfg.TenantID)
		_, _ = fmt.Fprintf(a.stdout, "User: %s <%s>\n", user.Name, user.Email)
		_, _ = fmt.Fprintf(a.stdout, "Token: %s\n", tokenPreview(cfg.APIToken))
		return nil

	case "logout":
		fs := flag.NewFlagSet("auth logout", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		baseURL := fs.String("base-url", defaultBaseURL(), "API base URL")
		refreshToken := fs.String("refresh-token", "", "Refresh token to revoke on the server")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*refreshToken) != "" {
			client := newAPIClient(*baseURL, "")
			if err := client.logout(ctx, strings.TrimSpace(*refreshToken)); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(a.stdout, "Revoked refresh session")
		}
		if err := deleteConfig(); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(a.stdout, "Removed local CLI config")
		return nil

	default:
		return fmt.Errorf("unknown auth subcommand %q", args[0])
	}
}

func (a *cliApp) runTenant(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("tenant subcommand required")
	}

	switch args[0] {
	case "create":
		_, client, err := a.loadTokenClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("tenant create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		name := fs.String("name", "", "Tenant name")
		slug := fs.String("slug", "", "Tenant slug")
		settingsJSON := fs.String("settings-json", "", "Tenant settings JSON object")
		settingsFile := fs.String("settings-file", "", "Path to tenant settings JSON file")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" || strings.TrimSpace(*slug) == "" {
			return errors.New("name and slug are required")
		}
		settings, err := parseTenantSettingsInput(*settingsJSON, *settingsFile)
		if err != nil {
			return err
		}

		created, err := client.createTenant(ctx, &tenant.CreateTenantRequest{
			Name:     strings.TrimSpace(*name),
			Slug:     strings.TrimSpace(*slug),
			Settings: settings,
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, created)
		}
		printTenant(a.stdout, created)
		return nil

	case "get":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("tenant get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		tenantID := fs.String("id", "", "Tenant id; defaults to configured tenant")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		targetTenantID := strings.TrimSpace(*tenantID)
		if targetTenantID == "" {
			targetTenantID = cfg.TenantID
		}

		record, err := client.getTenant(ctx, targetTenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, record)
		}
		printTenant(a.stdout, record)
		return nil

	case "update":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("tenant update", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		tenantID := fs.String("id", "", "Tenant id; defaults to configured tenant")
		name := fs.String("name", "", "New tenant name")
		settingsJSON := fs.String("settings-json", "", "Tenant settings JSON object")
		settingsFile := fs.String("settings-file", "", "Path to tenant settings JSON file")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		targetTenantID := strings.TrimSpace(*tenantID)
		if targetTenantID == "" {
			targetTenantID = cfg.TenantID
		}
		settings, err := parseTenantSettingsInput(*settingsJSON, *settingsFile)
		if err != nil {
			return err
		}
		nameValue := strings.TrimSpace(*name)
		if nameValue == "" && settings == nil {
			return errors.New("name, settings-json, or settings-file is required")
		}
		req := &tenant.UpdateTenantRequest{Settings: settings}
		if nameValue != "" {
			req.Name = &nameValue
		}

		updated, err := client.updateTenant(ctx, targetTenantID, req)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, updated)
		}
		printTenant(a.stdout, updated)
		return nil

	case "complete-onboarding":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("tenant complete-onboarding", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		tenantID := fs.String("id", "", "Tenant id; defaults to configured tenant")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		targetTenantID := strings.TrimSpace(*tenantID)
		if targetTenantID == "" {
			targetTenantID = cfg.TenantID
		}

		if err := client.completeTenantOnboarding(ctx, targetTenantID); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, map[string]any{"success": true, "tenant_id": targetTenantID})
		}
		_, _ = fmt.Fprintf(a.stdout, "Marked tenant %s onboarding complete\n", targetTenantID)
		return nil

	case "audit-events":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("tenant audit-events", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		tenantID := fs.String("id", "", "Tenant id; defaults to configured tenant")
		limit := fs.Int("limit", 50, "Maximum events to return")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *limit <= 0 || *limit > 200 {
			return errors.New("limit must be between 1 and 200")
		}
		targetTenantID := strings.TrimSpace(*tenantID)
		if targetTenantID == "" {
			targetTenantID = cfg.TenantID
		}

		events, err := client.listTenantAuditEvents(ctx, targetTenantID, *limit)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, events)
		}
		printTenantAuditEventsTable(a.stdout, events)
		return nil

	default:
		return fmt.Errorf("unknown tenant subcommand %q", args[0])
	}
}

func (a *cliApp) runUsers(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("users subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("users list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		users, err := client.listTenantUsers(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, users)
		}
		printTenantUsersTable(a.stdout, users)
		return nil

	case "update-role":
		fs := flag.NewFlagSet("users update-role", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		role := fs.String("role", "", "New role: admin, accountant, viewer")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" || strings.TrimSpace(*role) == "" {
			return errors.New("id and role are required")
		}
		if !tenant.IsValidRole(strings.TrimSpace(*role)) {
			return errors.New("role must be one of: admin, accountant, viewer")
		}

		if err := client.updateTenantUserRole(ctx, cfg.TenantID, strings.TrimSpace(*userID), strings.TrimSpace(*role)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Updated user %s role to %s\n", strings.TrimSpace(*userID), strings.TrimSpace(*role))
		return nil

	case "set-status":
		fs := flag.NewFlagSet("users set-status", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		activeFlag := fs.String("active", "", "Tenant access active state: true or false")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" || strings.TrimSpace(*activeFlag) == "" {
			return errors.New("id and active are required")
		}
		active, err := strconv.ParseBool(strings.TrimSpace(*activeFlag))
		if err != nil {
			return fmt.Errorf("parse active: %w", err)
		}

		if err := client.updateTenantUserStatus(ctx, cfg.TenantID, strings.TrimSpace(*userID), active); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Updated user %s active status to %t\n", strings.TrimSpace(*userID), active)
		return nil

	case "sessions":
		fs := flag.NewFlagSet("users sessions", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		includeInactive := fs.Bool("include-inactive", false, "Include revoked and expired sessions")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" {
			return errors.New("id is required")
		}

		sessions, err := client.listTenantUserAuthSessions(ctx, cfg.TenantID, strings.TrimSpace(*userID), *includeInactive)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, sessions)
		}
		printRefreshSessions(a.stdout, sessions)
		return nil

	case "security-events":
		fs := flag.NewFlagSet("users security-events", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		limit := fs.Int("limit", 50, "Maximum events to return")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" {
			return errors.New("id is required")
		}
		if *limit <= 0 || *limit > 200 {
			return errors.New("limit must be between 1 and 200")
		}

		events, err := client.listTenantUserSecurityAuditEvents(ctx, cfg.TenantID, strings.TrimSpace(*userID), *limit)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, events)
		}
		printSecurityAuditEvents(a.stdout, events)
		return nil

	case "api-tokens":
		fs := flag.NewFlagSet("users api-tokens", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" {
			return errors.New("id is required")
		}

		tokens, err := client.listTenantUserAPITokens(ctx, cfg.TenantID, strings.TrimSpace(*userID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, tokens)
		}
		printAPITokensTable(a.stdout, tokens)
		return nil

	case "revoke-api-token":
		fs := flag.NewFlagSet("users revoke-api-token", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		tokenID := fs.String("token-id", "", "API token id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" || strings.TrimSpace(*tokenID) == "" {
			return errors.New("id and token-id are required")
		}

		if err := client.revokeTenantUserAPIToken(ctx, cfg.TenantID, strings.TrimSpace(*userID), strings.TrimSpace(*tokenID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Revoked API token %s for user %s\n", strings.TrimSpace(*tokenID), strings.TrimSpace(*userID))
		return nil

	case "revoke-session":
		fs := flag.NewFlagSet("users revoke-session", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		sessionID := fs.String("session-id", "", "Refresh session id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" || strings.TrimSpace(*sessionID) == "" {
			return errors.New("id and session-id are required")
		}

		if err := client.revokeTenantUserAuthSession(ctx, cfg.TenantID, strings.TrimSpace(*userID), strings.TrimSpace(*sessionID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Revoked refresh session %s for user %s\n", strings.TrimSpace(*sessionID), strings.TrimSpace(*userID))
		return nil

	case "revoke-all-sessions":
		fs := flag.NewFlagSet("users revoke-all-sessions", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" {
			return errors.New("id is required")
		}

		if err := client.revokeTenantUserAuthSessions(ctx, cfg.TenantID, strings.TrimSpace(*userID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Revoked all refresh sessions for user %s\n", strings.TrimSpace(*userID))
		return nil

	case "remove":
		fs := flag.NewFlagSet("users remove", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		userID := fs.String("id", "", "User id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*userID) == "" {
			return errors.New("id is required")
		}

		if err := client.removeTenantUser(ctx, cfg.TenantID, strings.TrimSpace(*userID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Removed user %s\n", strings.TrimSpace(*userID))
		return nil

	default:
		return fmt.Errorf("unknown users subcommand %q", args[0])
	}
}

func (a *cliApp) runInvitations(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("invitations subcommand required")
	}

	switch args[0] {
	case "list":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("invitations list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		invitations, err := client.listInvitations(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, invitations)
		}
		printInvitationsTable(a.stdout, invitations)
		return nil

	case "create":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("invitations create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		email := fs.String("email", "", "Invitee email")
		role := fs.String("role", tenant.RoleViewer, "Role: admin, accountant, viewer")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*email) == "" || strings.TrimSpace(*role) == "" {
			return errors.New("email and role are required")
		}

		invitation, err := client.createInvitation(ctx, cfg.TenantID, &tenant.CreateInvitationRequest{
			Email: strings.TrimSpace(*email),
			Role:  strings.TrimSpace(*role),
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, invitation)
		}
		_, _ = fmt.Fprintf(a.stdout, "Invited %s as %s (%s)\n", invitation.Email, invitation.Role, invitation.ID)
		return nil

	case "revoke":
		cfg, client, err := a.loadAuthenticatedClient()
		if err != nil {
			return err
		}

		fs := flag.NewFlagSet("invitations revoke", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		invitationID := fs.String("id", "", "Invitation id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*invitationID) == "" {
			return errors.New("id is required")
		}

		if err := client.revokeInvitation(ctx, cfg.TenantID, strings.TrimSpace(*invitationID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Revoked invitation %s\n", strings.TrimSpace(*invitationID))
		return nil

	case "get":
		fs := flag.NewFlagSet("invitations get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		token := fs.String("token", "", "Invitation token")
		baseURL := fs.String("base-url", "", "API base URL; defaults to config or OA_BASE_URL")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*token) == "" {
			return errors.New("token is required")
		}
		client, err := a.loadPublicClient(*baseURL)
		if err != nil {
			return err
		}

		invitation, err := client.getInvitationByToken(ctx, strings.TrimSpace(*token))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, invitation)
		}
		printInvitationsTable(a.stdout, []tenant.UserInvitation{*invitation})
		return nil

	case "accept":
		fs := flag.NewFlagSet("invitations accept", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		token := fs.String("token", "", "Invitation token")
		password := fs.String("password", "", "Password for a new user")
		passwordStdin := fs.Bool("password-stdin", false, "Read password from stdin")
		name := fs.String("name", "", "Name for a new user")
		baseURL := fs.String("base-url", "", "API base URL; defaults to config or OA_BASE_URL")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*token) == "" {
			return errors.New("token is required")
		}
		passwordValue := ""
		if strings.TrimSpace(*password) != "" || *passwordStdin {
			var err error
			passwordValue, err = resolvePassword(*password, *passwordStdin)
			if err != nil {
				return err
			}
		}
		client, err := a.loadPublicClient(*baseURL)
		if err != nil {
			return err
		}

		membership, err := client.acceptInvitation(ctx, &tenant.AcceptInvitationRequest{
			Token:    strings.TrimSpace(*token),
			Password: passwordValue,
			Name:     strings.TrimSpace(*name),
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, membership)
		}
		printTenantMembership(a.stdout, membership)
		return nil

	default:
		return fmt.Errorf("unknown invitations subcommand %q", args[0])
	}
}

func (a *cliApp) runPlugins(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("plugins subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("plugins list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		plugins, err := client.listTenantPlugins(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, plugins)
		}
		printTenantPluginsTable(a.stdout, plugins)
		return nil

	case "enable":
		fs := flag.NewFlagSet("plugins enable", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		settingsJSON := fs.String("settings-json", "", "Tenant plugin settings JSON object")
		settingsFile := fs.String("settings-file", "", "Path to tenant plugin settings JSON file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		settings, err := parseRawJSONInput(*settingsJSON, *settingsFile, "{}")
		if err != nil {
			return err
		}

		if err := client.enableTenantPlugin(ctx, cfg.TenantID, strings.TrimSpace(*pluginID), settings); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Enabled tenant plugin %s\n", strings.TrimSpace(*pluginID))
		return nil

	case "disable":
		fs := flag.NewFlagSet("plugins disable", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}

		if err := client.disableTenantPlugin(ctx, cfg.TenantID, strings.TrimSpace(*pluginID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Disabled tenant plugin %s\n", strings.TrimSpace(*pluginID))
		return nil

	case "settings":
		return a.runPluginSettings(ctx, cfg, client, args[1:])
	case "runtime":
		return a.runPluginRuntime(ctx, cfg, client, args[1:])

	default:
		return fmt.Errorf("unknown plugins subcommand %q", args[0])
	}
}

func (a *cliApp) runPluginSettings(ctx context.Context, cfg *cliConfig, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("plugins settings subcommand required")
	}

	switch args[0] {
	case "get":
		fs := flag.NewFlagSet("plugins settings get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}

		settings, err := client.getTenantPluginSettings(ctx, cfg.TenantID, strings.TrimSpace(*pluginID))
		if err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal(settings, &value); err == nil {
			return printJSON(a.stdout, value)
		}
		_, err = fmt.Fprintln(a.stdout, string(settings))
		return err

	case "update":
		fs := flag.NewFlagSet("plugins settings update", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		settingsJSON := fs.String("settings-json", "", "Tenant plugin settings JSON object")
		settingsFile := fs.String("settings-file", "", "Path to tenant plugin settings JSON file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		settings, err := parseRawJSONInput(*settingsJSON, *settingsFile, "")
		if err != nil {
			return err
		}
		if len(settings) == 0 {
			return errors.New("settings-json or settings-file is required")
		}

		if err := client.updateTenantPluginSettings(ctx, cfg.TenantID, strings.TrimSpace(*pluginID), settings); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Updated tenant plugin %s settings\n", strings.TrimSpace(*pluginID))
		return nil

	default:
		return fmt.Errorf("unknown plugins settings subcommand %q", args[0])
	}
}

func (a *cliApp) runPluginRuntime(ctx context.Context, cfg *cliConfig, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("plugins runtime subcommand required")
	}

	switch args[0] {
	case "invoke":
		fs := flag.NewFlagSet("plugins runtime invoke", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		method := fs.String("method", http.MethodGet, "HTTP method")
		routePath := fs.String("path", "", "Plugin route path")
		rawQuery := fs.String("query", "", "Raw query string without leading question mark")
		bodyJSON := fs.String("body-json", "", "JSON request body")
		bodyFile := fs.String("body-file", "", "Path to JSON request body file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		if strings.TrimSpace(*routePath) == "" {
			return errors.New("path is required")
		}
		methodValue := strings.ToUpper(strings.TrimSpace(*method))
		switch methodValue {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return fmt.Errorf("unsupported method %q", strings.TrimSpace(*method))
		}

		body, err := parseRawJSONInput(*bodyJSON, *bodyFile, "")
		if err != nil {
			return err
		}
		payload, err := client.invokeTenantPluginRuntime(ctx, cfg.TenantID, strings.TrimSpace(*pluginID), methodValue, strings.TrimSpace(*routePath), strings.TrimSpace(*rawQuery), body)
		if err != nil {
			return err
		}
		if len(payload) == 0 {
			return nil
		}
		if _, err := a.stdout.Write(payload); err != nil {
			return err
		}
		if payload[len(payload)-1] != '\n' {
			_, err = fmt.Fprintln(a.stdout)
			return err
		}
		return nil

	default:
		return fmt.Errorf("unknown plugins runtime subcommand %q", args[0])
	}
}

func (a *cliApp) runAdmin(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("admin subcommand required")
	}
	_, client, err := a.loadTokenClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "plugins":
		return a.runAdminPlugins(ctx, client, args[1:])
	case "registries", "plugin-registries":
		return a.runAdminPluginRegistries(ctx, client, args[1:])
	case "backup", "backups":
		return a.runAdminBackup(ctx, client, args[1:])
	default:
		return fmt.Errorf("unknown admin subcommand %q", args[0])
	}
}

func (a *cliApp) runAdminBackup(ctx context.Context, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("admin backup subcommand required")
	}

	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("admin backup status", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		status, err := client.getAdminBackupStatus(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, status)
		}
		printBackupStatus(a.stdout, status)
		return nil

	default:
		return fmt.Errorf("unknown admin backup subcommand %q", args[0])
	}
}

func (a *cliApp) runAdminPluginRegistries(ctx context.Context, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("admin registries subcommand required")
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("admin registries list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		registries, err := client.listPluginRegistries(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, registries)
		}
		printPluginRegistriesTable(a.stdout, registries)
		return nil

	case "create":
		fs := flag.NewFlagSet("admin registries create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		name := fs.String("name", "", "Registry name")
		registryURL := fs.String("url", "", "Registry URL")
		description := fs.String("description", "", "Registry description")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" || strings.TrimSpace(*registryURL) == "" {
			return errors.New("name and url are required")
		}
		registry, err := client.addPluginRegistry(ctx, &plugin.CreateRegistryRequest{
			Name:        strings.TrimSpace(*name),
			URL:         strings.TrimSpace(*registryURL),
			Description: strings.TrimSpace(*description),
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, registry)
		}
		printPluginRegistriesTable(a.stdout, []plugin.Registry{*registry})
		return nil

	case "delete", "remove":
		fs := flag.NewFlagSet("admin registries delete", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		registryID := fs.String("id", "", "Registry id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*registryID) == "" {
			return errors.New("id is required")
		}
		if err := client.removePluginRegistry(ctx, strings.TrimSpace(*registryID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Removed plugin registry %s\n", strings.TrimSpace(*registryID))
		return nil

	case "sync":
		fs := flag.NewFlagSet("admin registries sync", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		registryID := fs.String("id", "", "Registry id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*registryID) == "" {
			return errors.New("id is required")
		}
		if err := client.syncPluginRegistry(ctx, strings.TrimSpace(*registryID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Synced plugin registry %s\n", strings.TrimSpace(*registryID))
		return nil

	default:
		return fmt.Errorf("unknown admin registries subcommand %q", args[0])
	}
}

func (a *cliApp) runAdminPlugins(ctx context.Context, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("admin plugins subcommand required")
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("admin plugins list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		plugins, err := client.listAdminPlugins(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, plugins)
		}
		printPluginsTable(a.stdout, plugins)
		return nil

	case "search":
		fs := flag.NewFlagSet("admin plugins search", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		query := fs.String("q", "", "Search query")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*query) == "" {
			return errors.New("q is required")
		}
		results, err := client.searchAdminPlugins(ctx, strings.TrimSpace(*query))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, results)
		}
		printPluginSearchResultsTable(a.stdout, results)
		return nil

	case "get":
		fs := flag.NewFlagSet("admin plugins get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		item, err := client.getAdminPlugin(ctx, strings.TrimSpace(*pluginID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, item)
		}
		printPluginsTable(a.stdout, []plugin.Plugin{*item})
		return nil

	case "install":
		fs := flag.NewFlagSet("admin plugins install", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		repositoryURL := fs.String("repository-url", "", "Plugin repository URL")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*repositoryURL) == "" {
			return errors.New("repository-url is required")
		}
		item, err := client.installAdminPlugin(ctx, &plugin.InstallPluginRequest{RepositoryURL: strings.TrimSpace(*repositoryURL)})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, item)
		}
		printPluginsTable(a.stdout, []plugin.Plugin{*item})
		return nil

	case "permissions":
		fs := flag.NewFlagSet("admin plugins permissions", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		permissions, err := client.listPluginPermissions(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, permissions)
		}
		printPluginPermissionsTable(a.stdout, permissions)
		return nil

	case "enable":
		fs := flag.NewFlagSet("admin plugins enable", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		permissions := stringListFlags{}
		fs.Var(&permissions, "permission", "Permission to grant; repeatable")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		if err := client.enableAdminPlugin(ctx, strings.TrimSpace(*pluginID), []string(permissions)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Enabled plugin %s\n", strings.TrimSpace(*pluginID))
		return nil

	case "disable":
		fs := flag.NewFlagSet("admin plugins disable", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		if err := client.disableAdminPlugin(ctx, strings.TrimSpace(*pluginID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Disabled plugin %s\n", strings.TrimSpace(*pluginID))
		return nil

	case "runtime":
		return a.runAdminPluginRuntime(ctx, client, args[1:])

	case "uninstall":
		fs := flag.NewFlagSet("admin plugins uninstall", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		if err := client.uninstallAdminPlugin(ctx, strings.TrimSpace(*pluginID)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Uninstalled plugin %s\n", strings.TrimSpace(*pluginID))
		return nil

	default:
		return fmt.Errorf("unknown admin plugins subcommand %q", args[0])
	}
}

func (a *cliApp) runAdminPluginRuntime(ctx context.Context, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("admin plugins runtime subcommand required")
	}

	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("admin plugins runtime status", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		status, err := client.getAdminPluginRuntimeStatus(ctx, strings.TrimSpace(*pluginID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, status)
		}
		printPluginRuntimeStatus(a.stdout, status)
		return nil

	case "restart":
		fs := flag.NewFlagSet("admin plugins runtime restart", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		pluginID := fs.String("id", "", "Plugin id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*pluginID) == "" {
			return errors.New("id is required")
		}
		status, err := client.restartAdminPluginRuntime(ctx, strings.TrimSpace(*pluginID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, status)
		}
		printPluginRuntimeStatus(a.stdout, status)
		return nil

	default:
		return fmt.Errorf("unknown admin plugins runtime subcommand %q", args[0])
	}
}

func (a *cliApp) runTokens(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("tokens subcommand required")
	}

	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("tokens list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		tokens, err := client.listAPITokens(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, tokens)
		}
		printAPITokensTable(a.stdout, tokens)
		return nil

	case "create":
		fs := flag.NewFlagSet("tokens create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		name := fs.String("name", "", "API token display name")
		expiresInDays := fs.Int("expires-in-days", 365, "Token lifetime in days (0 for no expiry)")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" {
			return errors.New("name is required")
		}

		result, err := client.createAPIToken(ctx, cfg.TenantID, &apitoken.CreateRequest{
			Name:      *name,
			ExpiresAt: parseDaysToExpiry(*expiresInDays),
		}, cfg.APIToken)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, result)
		}
		_, _ = fmt.Fprintf(a.stdout, "Created token %s (%s)\n", result.APIToken.Name, result.APIToken.ID)
		_, _ = fmt.Fprintf(a.stdout, "Token: %s\n", result.Token)
		return nil

	case "revoke":
		fs := flag.NewFlagSet("tokens revoke", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		tokenID := fs.String("id", "", "API token id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*tokenID) == "" {
			return errors.New("id is required")
		}

		if err := client.revokeAPIToken(ctx, cfg.TenantID, *tokenID); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(a.stdout, "Revoked token %s\n", *tokenID)
		return nil

	default:
		return fmt.Errorf("unknown tokens subcommand %q", args[0])
	}
}

func (a *cliApp) runContacts(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("contacts subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("contacts list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		contactType := fs.String("type", "", "Contact type: CUSTOMER, SUPPLIER, BOTH")
		search := fs.String("search", "", "Search term")
		activeOnly := fs.Bool("active-only", false, "List only active contacts")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		filter := contacts.ContactFilter{
			ActiveOnly: *activeOnly,
			Search:     strings.TrimSpace(*search),
		}
		if trimmed := strings.TrimSpace(*contactType); trimmed != "" {
			filter.ContactType = contacts.ContactType(strings.ToUpper(trimmed))
		}

		contactsList, err := client.listContacts(ctx, cfg.TenantID, filter)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, contactsList)
		}
		printContactsTable(a.stdout, contactsList)
		return nil

	case "create":
		fs := flag.NewFlagSet("contacts create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		name := fs.String("name", "", "Contact name")
		contactType := fs.String("type", "CUSTOMER", "Contact type: CUSTOMER, SUPPLIER, BOTH")
		code := fs.String("code", "", "Contact code")
		email := fs.String("email", "", "Email")
		phone := fs.String("phone", "", "Phone")
		regCode := fs.String("reg-code", "", "Registration code")
		addressLine1 := fs.String("address-line1", "", "Address line 1")
		addressLine2 := fs.String("address-line2", "", "Address line 2")
		city := fs.String("city", "", "City")
		postalCode := fs.String("postal-code", "", "Postal code")
		countryCode := fs.String("country-code", "CA", "Country code")
		notes := fs.String("notes", "", "Notes")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" {
			return errors.New("name is required")
		}

		contact, err := client.createContact(ctx, cfg.TenantID, &contacts.CreateContactRequest{
			Code:         strings.TrimSpace(*code),
			Name:         strings.TrimSpace(*name),
			ContactType:  contacts.ContactType(strings.ToUpper(strings.TrimSpace(*contactType))),
			RegCode:      strings.TrimSpace(*regCode),
			Email:        strings.TrimSpace(*email),
			Phone:        strings.TrimSpace(*phone),
			AddressLine1: strings.TrimSpace(*addressLine1),
			AddressLine2: strings.TrimSpace(*addressLine2),
			City:         strings.TrimSpace(*city),
			PostalCode:   strings.TrimSpace(*postalCode),
			CountryCode:  strings.ToUpper(strings.TrimSpace(*countryCode)),
			Notes:        strings.TrimSpace(*notes),
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, contact)
		}
		_, _ = fmt.Fprintf(a.stdout, "Created contact %s (%s)\n", contact.Name, contact.ID)
		return nil

	case "get":
		fs := flag.NewFlagSet("contacts get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		contactID := fs.String("id", "", "Contact id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*contactID) == "" {
			return errors.New("id is required")
		}

		contact, err := client.getContact(ctx, cfg.TenantID, strings.TrimSpace(*contactID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, contact)
		}
		printContact(a.stdout, contact)
		return nil

	case "update":
		fs := flag.NewFlagSet("contacts update", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		contactID := fs.String("id", "", "Contact id")
		name := fs.String("name", "", "Contact name")
		email := fs.String("email", "", "Email")
		phone := fs.String("phone", "", "Phone")
		regCode := fs.String("reg-code", "", "Registration code")
		addressLine1 := fs.String("address-line1", "", "Address line 1")
		addressLine2 := fs.String("address-line2", "", "Address line 2")
		city := fs.String("city", "", "City")
		postalCode := fs.String("postal-code", "", "Postal code")
		countryCode := fs.String("country-code", "", "Country code")
		notes := fs.String("notes", "", "Notes")
		active := fs.String("active", "", "Set active state: true or false")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*contactID) == "" {
			return errors.New("id is required")
		}

		req := &contacts.UpdateContactRequest{
			Name:         optionalStringPtr(*name),
			RegCode:      optionalStringPtr(*regCode),
			Email:        optionalStringPtr(*email),
			Phone:        optionalStringPtr(*phone),
			AddressLine1: optionalStringPtr(*addressLine1),
			AddressLine2: optionalStringPtr(*addressLine2),
			City:         optionalStringPtr(*city),
			PostalCode:   optionalStringPtr(*postalCode),
			CountryCode:  optionalUpperStringPtr(*countryCode),
			Notes:        optionalStringPtr(*notes),
		}
		if strings.TrimSpace(*active) != "" {
			parsed, err := strconv.ParseBool(strings.TrimSpace(*active))
			if err != nil {
				return fmt.Errorf("parse active: %w", err)
			}
			req.IsActive = &parsed
		}

		contact, err := client.updateContact(ctx, cfg.TenantID, strings.TrimSpace(*contactID), req)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, contact)
		}
		printContact(a.stdout, contact)
		return nil

	case "delete":
		fs := flag.NewFlagSet("contacts delete", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		contactID := fs.String("id", "", "Contact id")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*contactID) == "" {
			return errors.New("id is required")
		}

		result, err := client.deleteContact(ctx, cfg.TenantID, strings.TrimSpace(*contactID))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, result)
		}
		_, _ = fmt.Fprintf(a.stdout, "Deleted contact %s\n", strings.TrimSpace(*contactID))
		return nil

	case "import":
		fs := flag.NewFlagSet("contacts import", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		filePath := fs.String("file", "", "CSV file path")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*filePath) == "" {
			return errors.New("file is required")
		}

		content, fileName, err := readCSVInput(*filePath)
		if err != nil {
			return err
		}
		result, err := client.importContacts(ctx, cfg.TenantID, &contacts.ImportContactsRequest{
			FileName:   fileName,
			CSVContent: content,
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, result)
		}
		_, _ = fmt.Fprintf(a.stdout, "Processed %d rows, created %d contacts, skipped %d rows\n", result.RowsProcessed, result.ContactsCreated, result.RowsSkipped)
		return nil

	default:
		return fmt.Errorf("unknown contacts subcommand %q", args[0])
	}
}

func (a *cliApp) runEmail(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("email subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "smtp":
		return a.runEmailSMTP(ctx, cfg, client, args[1:])
	case "log":
		fs := flag.NewFlagSet("email log", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		limitFlag := fs.String("limit", "50", "Number of email log entries")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		limit, err := parseRequiredPositiveInt("limit", *limitFlag)
		if err != nil {
			return err
		}

		logs, err := client.listEmailLog(ctx, cfg.TenantID, limit)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, logs)
		}
		printEmailLogsTable(a.stdout, logs)
		return nil
	default:
		return fmt.Errorf("unknown email subcommand %q", args[0])
	}
}

func (a *cliApp) runEmailSMTP(ctx context.Context, cfg *cliConfig, client *apiClient, args []string) error {
	if len(args) == 0 {
		return errors.New("email smtp subcommand required")
	}

	switch args[0] {
	case "get":
		fs := flag.NewFlagSet("email smtp get", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}

		config, err := client.getSMTPConfig(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, config)
		}
		printSMTPConfig(a.stdout, config)
		return nil
	case "update":
		fs := flag.NewFlagSet("email smtp update", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		host := fs.String("host", "", "SMTP host")
		portFlag := fs.String("port", "587", "SMTP port")
		username := fs.String("username", "", "SMTP username")
		password := fs.String("password", "", "SMTP password")
		fromEmail := fs.String("from-email", "", "From email address")
		fromName := fs.String("from-name", "", "From display name")
		useTLS := fs.Bool("use-tls", true, "Use TLS")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*host) == "" {
			return errors.New("host is required")
		}
		if strings.TrimSpace(*fromEmail) == "" {
			return errors.New("from-email is required")
		}
		portValue, err := parseRequiredPositiveInt("port", *portFlag)
		if err != nil {
			return err
		}

		req := &email.UpdateSMTPConfigRequest{
			Host:      strings.TrimSpace(*host),
			Port:      portValue,
			Username:  strings.TrimSpace(*username),
			Password:  *password,
			FromEmail: strings.TrimSpace(*fromEmail),
			FromName:  strings.TrimSpace(*fromName),
			UseTLS:    *useTLS,
		}
		if err := client.updateSMTPConfig(ctx, cfg.TenantID, req); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, map[string]string{"status": "updated"})
		}
		_, _ = fmt.Fprintln(a.stdout, "Updated SMTP configuration")
		return nil
	case "test":
		fs := flag.NewFlagSet("email smtp test", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		recipientEmail := fs.String("recipient-email", "", "Recipient email")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*recipientEmail) == "" {
			return errors.New("recipient-email is required")
		}

		result, err := client.testSMTP(ctx, cfg.TenantID, &email.TestSMTPRequest{RecipientEmail: strings.TrimSpace(*recipientEmail)})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, result)
		}
		printSMTPTestResponse(a.stdout, result)
		return nil
	default:
		return fmt.Errorf("unknown email smtp subcommand %q", args[0])
	}
}

func (a *cliApp) loadAuthenticatedClient() (*cliConfig, *apiClient, error) {
	cfg, client, err := a.loadTokenClient()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(cfg.TenantID) == "" {
		return nil, nil, errors.New("no tenant configured, run `oa auth init` first")
	}
	return cfg, client, nil
}

func (a *cliApp) loadTokenClient() (*cliConfig, *apiClient, error) {
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(cfg.APIToken) == "" {
		return nil, nil, errors.New("no API token configured, run `oa auth init` first")
	}
	return cfg, newAPIClient(cfg.BaseURL, cfg.APIToken), nil
}

func (a *cliApp) loadPublicClient(baseURL string) (*apiClient, error) {
	if strings.TrimSpace(baseURL) != "" {
		return newAPIClient(baseURL, ""), nil
	}
	cfg, err := loadRuntimeConfig()
	if err != nil {
		return nil, err
	}
	return newAPIClient(cfg.BaseURL, ""), nil
}

func resolvePassword(password string, passwordStdin bool) (string, error) {
	if strings.TrimSpace(password) != "" {
		return password, nil
	}
	if !passwordStdin {
		return "", errors.New("password is required")
	}

	reader := bufio.NewReader(os.Stdin)
	value, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	value = strings.TrimRight(value, "\r\n")
	if value == "" {
		return "", errors.New("password from stdin is empty")
	}
	return value, nil
}

func resolvePasswordPair(currentPassword, newPassword string, passwordsStdin bool) (string, string, error) {
	if strings.TrimSpace(currentPassword) != "" && strings.TrimSpace(newPassword) != "" {
		return currentPassword, newPassword, nil
	}
	if !passwordsStdin {
		return "", "", errors.New("current-password and new-password are required")
	}

	reader := bufio.NewReader(os.Stdin)
	currentValue, err := readPasswordLine(reader, "current password")
	if err != nil {
		return "", "", err
	}
	newValue, err := readPasswordLine(reader, "new password")
	if err != nil {
		return "", "", err
	}
	return currentValue, newValue, nil
}

func readPasswordLine(reader *bufio.Reader, label string) (string, error) {
	value, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read %s from stdin: %w", label, err)
	}
	value = strings.TrimRight(value, "\r\n")
	if value == "" {
		return "", fmt.Errorf("%s from stdin is empty", label)
	}
	return value, nil
}

func parseTenantSettingsInput(settingsJSON, settingsFile string) (*tenant.TenantSettings, error) {
	settingsJSON = strings.TrimSpace(settingsJSON)
	settingsFile = strings.TrimSpace(settingsFile)
	if settingsJSON == "" && settingsFile == "" {
		return nil, nil
	}
	if settingsJSON != "" && settingsFile != "" {
		return nil, errors.New("use either settings-json or settings-file, not both")
	}

	payload := []byte(settingsJSON)
	if settingsFile != "" {
		content, err := os.ReadFile(settingsFile)
		if err != nil {
			return nil, fmt.Errorf("read settings file: %w", err)
		}
		payload = content
	}

	var settings tenant.TenantSettings
	if err := json.Unmarshal(payload, &settings); err != nil {
		return nil, fmt.Errorf("parse tenant settings JSON: %w", err)
	}
	return &settings, nil
}

func parseRawJSONInput(inlineJSON, filePath, defaultJSON string) (json.RawMessage, error) {
	inlineJSON = strings.TrimSpace(inlineJSON)
	filePath = strings.TrimSpace(filePath)
	if inlineJSON == "" && filePath == "" {
		if strings.TrimSpace(defaultJSON) == "" {
			return nil, nil
		}
		return json.RawMessage(defaultJSON), nil
	}
	if inlineJSON != "" && filePath != "" {
		return nil, errors.New("use either settings-json or settings-file, not both")
	}

	payload := []byte(inlineJSON)
	if filePath != "" {
		content, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read settings file: %w", err)
		}
		payload = content
	}

	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}
	return json.RawMessage(payload), nil
}

func parseRequiredPositiveInt(name, value string) (int, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, fmt.Errorf("%s is required", name)
	}
	parsed, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}
	return parsed, nil
}

func optionalStringPtr(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func optionalUpperStringPtr(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	upper := strings.ToUpper(trimmed)
	return &upper
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

type stringListFlags []string

func (f *stringListFlags) Set(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return errors.New("value cannot be empty")
	}
	*f = append(*f, trimmed)
	return nil
}

func (f *stringListFlags) String() string {
	if f == nil {
		return ""
	}
	return strings.Join(*f, ",")
}

func resolveTenantMembership(memberships []tenant.TenantMembership, selector string) (*tenant.TenantMembership, error) {
	if len(memberships) == 0 {
		return nil, errors.New("no tenant memberships found for this user")
	}

	normalizedSelector := normalizeSelector(selector)
	if normalizedSelector != "" {
		for _, membership := range memberships {
			if normalizedSelector == normalizeSelector(membership.Tenant.ID) ||
				normalizedSelector == normalizeSelector(membership.Tenant.Slug) ||
				normalizedSelector == normalizeSelector(membership.Tenant.Name) {
				match := membership
				return &match, nil
			}
		}
		return nil, fmt.Errorf("tenant %q not found in your memberships", selector)
	}

	for _, membership := range memberships {
		if membership.IsDefault {
			match := membership
			return &match, nil
		}
	}

	if len(memberships) == 1 {
		match := memberships[0]
		return &match, nil
	}

	var options []string
	for _, membership := range memberships {
		options = append(options, fmt.Sprintf("%s (%s)", membership.Tenant.Name, membership.Tenant.Slug))
	}
	return nil, fmt.Errorf("multiple tenants found; specify --tenant. Available: %s", strings.Join(options, ", "))
}

func readCSVInput(filePath string) (content string, fileName string, err error) {
	data, fileName, err := readFileInput(filePath, "stdin.csv")
	if err != nil {
		return "", "", err
	}
	return string(data), fileName, nil
}

func readFileInput(filePath string, stdinFileName string) (content []byte, fileName string, err error) {
	if filePath == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, "", fmt.Errorf("read stdin: %w", err)
		}
		return data, stdinFileName, nil
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("read file %s: %w", filePath, err)
	}

	return data, filepath.Base(filePath), nil
}
