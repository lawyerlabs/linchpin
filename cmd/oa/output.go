package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/backupstatus"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func printJSON(w io.Writer, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json output: %w", err)
	}
	_, err = fmt.Fprintln(w, string(payload))
	return err
}

func printRawJSON(w io.Writer, payload json.RawMessage) error {
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		_, writeErr := fmt.Fprintln(w, string(payload))
		return writeErr
	}
	return printJSON(w, value)
}

func printLoginResponse(w io.Writer, resp *loginResponse) {
	_, _ = fmt.Fprintf(w, "Access token: %s\n", resp.AccessToken)
	if strings.TrimSpace(resp.RefreshToken) != "" {
		_, _ = fmt.Fprintf(w, "Refresh token: %s\n", resp.RefreshToken)
	}
	if strings.TrimSpace(resp.TokenType) != "" {
		_, _ = fmt.Fprintf(w, "Token type: %s\n", resp.TokenType)
	}
	if resp.ExpiresIn > 0 {
		_, _ = fmt.Fprintf(w, "Expires in: %d seconds\n", resp.ExpiresIn)
	}
	if resp.User != nil {
		_, _ = fmt.Fprintf(w, "User: %s <%s> (%s)\n", resp.User.Name, resp.User.Email, resp.User.ID)
	}
}

func printRefreshSessions(w io.Writer, sessions []refreshSession) {
	if len(sessions) == 0 {
		_, _ = fmt.Fprintln(w, "No refresh sessions found")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tCREATED\tLAST USED\tEXPIRES\tSTATUS")
	for _, session := range sessions {
		status := "active"
		if session.RevokedAt != nil {
			status = "revoked"
		} else if time.Now().After(session.ExpiresAt) {
			status = "expired"
		}
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\n",
			session.ID,
			session.CreatedAt.Format(time.RFC3339),
			formatTimePtr(session.LastUsedAt),
			session.ExpiresAt.Format(time.RFC3339),
			status,
		)
	}
	_ = tw.Flush()
}

func printSecurityAuditEvents(w io.Writer, events []auth.SecurityAuditEvent) {
	if len(events) == 0 {
		_, _ = fmt.Fprintln(w, "No security audit events found")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CREATED\tACTION\tACTOR\tTARGET\tIP\tMETADATA")
	for _, event := range events {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			event.CreatedAt.Format(time.RFC3339),
			event.Action,
			firstNonEmpty(event.ActorEmail, event.ActorUserID, "-"),
			firstNonEmpty(event.TargetEmail, event.TargetUserID, "-"),
			firstNonEmpty(event.RequestIP, "-"),
			formatStringMap(event.Metadata),
		)
	}
	_ = tw.Flush()
}

func printAPITokensTable(w io.Writer, tokens []apitoken.APIToken) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tEXPIRES\tLAST USED\tCREATED")
	for _, token := range tokens {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			token.ID,
			token.Name,
			token.TokenPrefix,
			formatTimePtr(token.ExpiresAt),
			formatTimePtr(token.LastUsedAt),
			token.CreatedAt.Format(time.RFC3339),
		)
	}
	_ = tw.Flush()
}

func printTenant(w io.Writer, tenantRecord *tenant.Tenant) {
	_, _ = fmt.Fprintf(w, "Tenant %s (%s)\n", tenantRecord.Name, tenantRecord.ID)
	if strings.TrimSpace(tenantRecord.Slug) != "" {
		_, _ = fmt.Fprintf(w, "Slug: %s\n", tenantRecord.Slug)
	}
	if strings.TrimSpace(tenantRecord.SchemaName) != "" {
		_, _ = fmt.Fprintf(w, "Schema: %s\n", tenantRecord.SchemaName)
	}
	_, _ = fmt.Fprintf(w, "Active: %t\n", tenantRecord.IsActive)
	_, _ = fmt.Fprintf(w, "Onboarding complete: %t\n", tenantRecord.OnboardingCompleted)
	_, _ = fmt.Fprintf(w, "Country: %s\n", tenantRecord.Settings.CountryCode)
	_, _ = fmt.Fprintf(w, "Timezone: %s\n", tenantRecord.Settings.Timezone)
	if strings.TrimSpace(tenantRecord.Settings.Email) != "" {
		_, _ = fmt.Fprintf(w, "Email: %s\n", tenantRecord.Settings.Email)
	}
	if strings.TrimSpace(tenantRecord.Settings.RegCode) != "" {
		_, _ = fmt.Fprintf(w, "Registration code: %s\n", tenantRecord.Settings.RegCode)
	}
}

func printTenantUsersTable(w io.Writer, users []tenant.TenantUser) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "USER\tROLE\tDEFAULT\tACTIVE\tCREATED")
	for _, user := range users {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%t\t%t\t%s\n",
			user.UserID,
			user.Role,
			user.IsDefault,
			user.IsActive,
			user.CreatedAt.Format(time.RFC3339),
		)
	}
	_ = tw.Flush()
}

func printInvitationsTable(w io.Writer, invitations []tenant.UserInvitation) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tEMAIL\tROLE\tTENANT\tEXPIRES\tCREATED")
	for _, invitation := range invitations {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			invitation.ID,
			invitation.Email,
			invitation.Role,
			firstNonEmpty(invitation.TenantName, invitation.TenantID),
			invitation.ExpiresAt.Format(time.RFC3339),
			invitation.CreatedAt.Format(time.RFC3339),
		)
	}
	_ = tw.Flush()
}

func printTenantAuditEventsTable(w io.Writer, events []tenant.TenantAuditEvent) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CREATED\tACTION\tACTOR\tTARGET\tEMAIL\tMETADATA")
	for _, event := range events {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			event.CreatedAt.Format(time.RFC3339),
			event.Action,
			event.ActorUserID,
			event.TargetType+":"+event.TargetID,
			event.TargetEmail,
			formatStringMap(event.Metadata),
		)
	}
	_ = tw.Flush()
}

func formatStringMap(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, ", ")
}

func printTenantMembership(w io.Writer, membership *tenant.TenantMembership) {
	_, _ = fmt.Fprintf(w, "Joined tenant %s (%s) as %s\n", membership.Tenant.Name, membership.Tenant.ID, membership.Role)
	if strings.TrimSpace(membership.Tenant.Slug) != "" {
		_, _ = fmt.Fprintf(w, "Slug: %s\n", membership.Tenant.Slug)
	}
	_, _ = fmt.Fprintf(w, "Default: %t\n", membership.IsDefault)
}

func printTenantMembershipsTable(w io.Writer, memberships []tenant.TenantMembership) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSLUG\tROLE\tDEFAULT")
	for _, membership := range memberships {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%t\n",
			membership.Tenant.ID,
			membership.Tenant.Name,
			membership.Tenant.Slug,
			membership.Role,
			membership.IsDefault,
		)
	}
	_ = tw.Flush()
}

func printPluginRegistriesTable(w io.Writer, registries []plugin.Registry) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tURL\tOFFICIAL\tACTIVE\tLAST SYNC")
	for _, registry := range registries {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%t\t%t\t%s\n",
			registry.ID,
			registry.Name,
			registry.URL,
			registry.IsOfficial,
			registry.IsActive,
			formatTimePtr(registry.LastSyncedAt),
		)
	}
	_ = tw.Flush()
}

func printPluginsTable(w io.Writer, plugins []plugin.Plugin) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tDISPLAY\tVERSION\tSTATE\tREPOSITORY")
	for _, item := range plugins {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\n",
			item.ID,
			item.Name,
			item.DisplayName,
			item.Version,
			item.State,
			item.RepositoryURL,
		)
	}
	_ = tw.Flush()
}

func printPluginSearchResultsTable(w io.Writer, results []plugin.PluginSearchResult) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tDISPLAY\tVERSION\tREGISTRY\tREPOSITORY")
	for _, result := range results {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\n",
			result.Plugin.Name,
			result.Plugin.DisplayName,
			result.Plugin.Version,
			result.Registry,
			result.Plugin.Repository,
		)
	}
	_ = tw.Flush()
}

func printPluginPermissionsTable(w io.Writer, permissions map[string]plugin.Permission) {
	keys := make([]string, 0, len(permissions))
	for key := range permissions {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tCATEGORY\tRISK\tDESCRIPTION")
	for _, key := range keys {
		permission := permissions[key]
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", permission.Name, permission.Category, permission.Risk, permission.Description)
	}
	_ = tw.Flush()
}

func printTenantPluginsTable(w io.Writer, plugins []plugin.TenantPlugin) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PLUGIN\tNAME\tENABLED\tTENANT\tUPDATED")
	for _, tenantPlugin := range plugins {
		name := tenantPlugin.PluginID.String()
		if tenantPlugin.Plugin != nil && strings.TrimSpace(tenantPlugin.Plugin.DisplayName) != "" {
			name = tenantPlugin.Plugin.DisplayName
		}
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%t\t%s\t%s\n",
			tenantPlugin.PluginID,
			name,
			tenantPlugin.IsEnabled,
			tenantPlugin.TenantID,
			tenantPlugin.UpdatedAt.Format(time.RFC3339),
		)
	}
	_ = tw.Flush()
}

func printBackupStatus(w io.Writer, status *backupstatus.Status) {
	if status == nil || status.State == backupstatus.StateNotConfigured {
		_, _ = fmt.Fprintln(w, "Backups: not reported on this installation")
		return
	}
	offsite := "not set up"
	if status.OffsiteConfigured {
		offsite = "set up"
	}
	_, _ = fmt.Fprintf(w, "Backups: %s\n", status.State)
	_, _ = fmt.Fprintf(w, "Last full backup: %s\n", formatTimePtr(status.LastSuccessAt))
	_, _ = fmt.Fprintf(w, "Last attempt: %s\n", formatTimePtr(status.LastAttemptAt))
	_, _ = fmt.Fprintf(w, "Off-site backup: %s\n", offsite)
	if len(status.Repositories) == 0 {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REPOSITORY\tSET UP\tRESULT\tLAST SUCCESS\tLAST ATTEMPT\tERROR CODE")
	for _, repo := range status.Repositories {
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%s\t%s\t%s\n",
			repo.Name,
			repo.Configured,
			repo.Result,
			formatTimePtr(repo.LastSuccessAt),
			formatTimePtr(repo.LastAttemptAt),
			emptyDash(repo.ErrorCode),
		)
	}
	_ = tw.Flush()
}

func printPluginRuntimeStatus(w io.Writer, status *plugin.PluginRuntimeStatus) {
	if status == nil {
		_, _ = fmt.Fprintln(w, "No plugin runtime status")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PLUGIN\tRUNTIME\tSTATE\tHEALTH\tPID\tRESTARTS\tCRASHES\tMESSAGE")
	_, _ = fmt.Fprintf(
		tw,
		"%s\t%s\t%s\t%s\t%s\t%d\t%d\t%s\n",
		formatRuntimePluginName(status),
		status.Runtime,
		status.State,
		status.Health,
		formatIntPtr(status.PID),
		status.RestartCount,
		status.CrashCount,
		emptyDash(status.Message),
	)
	_ = tw.Flush()
	if status.BackoffUntil != nil {
		_, _ = fmt.Fprintf(w, "Backoff until: %s\n", status.BackoffUntil.Format(time.RFC3339))
	}
	if status.LastError != "" {
		_, _ = fmt.Fprintf(w, "Last error: %s\n", status.LastError)
	}
}

func formatRuntimePluginName(status *plugin.PluginRuntimeStatus) string {
	if status == nil {
		return "-"
	}
	if strings.TrimSpace(status.DisplayName) != "" {
		return status.DisplayName
	}
	if strings.TrimSpace(status.PluginName) != "" {
		return status.PluginName
	}
	if status.PluginID != uuid.Nil {
		return status.PluginID.String()
	}
	return "-"
}

func emptyDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func printContactsTable(w io.Writer, contactsList []contacts.Contact) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tTYPE\tEMAIL\tACTIVE")
	for _, contact := range contactsList {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\n", contact.ID, contact.Name, contact.ContactType, contact.Email, contact.IsActive)
	}
	_ = tw.Flush()
}

func printContact(w io.Writer, contact *contacts.Contact) {
	_, _ = fmt.Fprintf(w, "Contact %s (%s)\n", contact.Name, contact.ContactType)
	_, _ = fmt.Fprintf(w, "ID: %s\n", contact.ID)
	if strings.TrimSpace(contact.Code) != "" {
		_, _ = fmt.Fprintf(w, "Code: %s\n", contact.Code)
	}
	if strings.TrimSpace(contact.Email) != "" {
		_, _ = fmt.Fprintf(w, "Email: %s\n", contact.Email)
	}
	if strings.TrimSpace(contact.Phone) != "" {
		_, _ = fmt.Fprintf(w, "Phone: %s\n", contact.Phone)
	}
	if strings.TrimSpace(contact.RegCode) != "" {
		_, _ = fmt.Fprintf(w, "Registration code: %s\n", contact.RegCode)
	}
	if strings.TrimSpace(contact.AddressLine1) != "" {
		_, _ = fmt.Fprintf(w, "Address: %s\n", contact.AddressLine1)
	}
	if strings.TrimSpace(contact.City) != "" || strings.TrimSpace(contact.PostalCode) != "" {
		_, _ = fmt.Fprintf(w, "City: %s %s\n", contact.PostalCode, contact.City)
	}
	if strings.TrimSpace(contact.CountryCode) != "" {
		_, _ = fmt.Fprintf(w, "Country: %s\n", contact.CountryCode)
	}
	_, _ = fmt.Fprintf(w, "Active: %t\n", contact.IsActive)
	if strings.TrimSpace(contact.Notes) != "" {
		_, _ = fmt.Fprintf(w, "Notes: %s\n", contact.Notes)
	}
}

func printSMTPConfig(w io.Writer, config *email.SMTPConfig) {
	_, _ = fmt.Fprintf(w, "SMTP configuration\n")
	_, _ = fmt.Fprintf(w, "Host: %s\n", config.Host)
	_, _ = fmt.Fprintf(w, "Port: %d\n", config.Port)
	_, _ = fmt.Fprintf(w, "Username: %s\n", config.Username)
	_, _ = fmt.Fprintf(w, "From: %s <%s>\n", config.FromName, config.FromEmail)
	_, _ = fmt.Fprintf(w, "Use TLS: %t\n", config.UseTLS)
	_, _ = fmt.Fprintf(w, "Configured: %t\n", config.IsConfigured())
}

func printSMTPTestResponse(w io.Writer, result *email.TestSMTPResponse) {
	_, _ = fmt.Fprintf(w, "SMTP test result\n")
	_, _ = fmt.Fprintf(w, "Success: %t\n", result.Success)
	if strings.TrimSpace(result.Message) != "" {
		_, _ = fmt.Fprintf(w, "Message: %s\n", result.Message)
	}
}

func printEmailLogsTable(w io.Writer, logs []email.EmailLog) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTYPE\tRECIPIENT\tSUBJECT\tSTATUS\tSENT\tERROR")
	for _, log := range logs {
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			log.ID,
			log.EmailType,
			log.RecipientEmail,
			log.Subject,
			log.Status,
			formatTimePtr(log.SentAt),
			log.ErrorMessage,
		)
	}
	_ = tw.Flush()
}

func formatTimePtr(value *time.Time) string {
	if value == nil {
		return "-"
	}
	return value.Format(time.RFC3339)
}

func formatIntPtr(value *int) string {
	if value == nil {
		return "-"
	}
	return strconv.Itoa(*value)
}

func tokenPreview(rawToken string) string {
	if len(rawToken) <= 14 {
		return rawToken
	}
	return rawToken[:14] + "..."
}

func normalizeSelector(selector string) string {
	return strings.ToLower(strings.TrimSpace(selector))
}
