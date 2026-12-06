package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

var (
	testSMTPWithService = func(ctx context.Context, service *email.Service, tenantID, recipientEmail string) (*email.TestSMTPResponse, error) {
		return service.TestSMTP(ctx, tenantID, recipientEmail)
	}
)

func parseIntParam(s string) (int, error) {
	var i int
	_, err := fmt.Sscanf(s, "%d", &i)
	return i, err
}

// =============================================================================
// CONTACTS HANDLERS
// =============================================================================

// ListContacts returns all contacts for a tenant
// @Summary List contacts
// @Description Get all contacts (customers/suppliers) for a tenant
// @Tags Contacts
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param active_only query bool false "Filter for active contacts only"
// @Param type query string false "Filter by contact type (CUSTOMER, SUPPLIER, BOTH)"
// @Param search query string false "Search by name or email"
// @Success 200 {array} contacts.Contact
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts [get]
func (h *Handlers) ListContacts(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	filter := &contacts.ContactFilter{
		ActiveOnly: r.URL.Query().Get("active_only") == "true",
		Search:     r.URL.Query().Get("search"),
	}

	if contactType := r.URL.Query().Get("type"); contactType != "" {
		filter.ContactType = contacts.ContactType(contactType)
	}

	contactsList, err := h.contactsService.List(r.Context(), tenantID, schemaName, filter)
	if err != nil {
		log.Printf("Failed to list contacts for tenant %s (schema: %s): %v", tenantID, schemaName, err)
		respondError(w, http.StatusInternalServerError, "Failed to list contacts")
		return
	}

	respondJSON(w, http.StatusOK, contactsList)
}

// CreateContact creates a new contact
// @Summary Create contact
// @Description Create a new contact (customer/supplier)
// @Tags Contacts
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body contacts.CreateContactRequest true "Contact details"
// @Success 201 {object} contacts.Contact
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts [post]
func (h *Handlers) CreateContact(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	var req contacts.CreateContactRequest
	if !decodeJSONRequest(w, r, &req) {
		return
	}

	if req.Name == "" {
		respondError(w, http.StatusBadRequest, "Name is required")
		return
	}

	if req.ContactType == "" {
		req.ContactType = contacts.ContactTypeCustomer
	}

	contact, err := h.contactsService.Create(r.Context(), tenantID, schemaName, &req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, contact)
}

// ImportContacts imports contacts from CSV data.
// @Summary Import contacts
// @Description Import contacts from CSV data and skip duplicate or invalid rows
// @Tags Contacts
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body contacts.ImportContactsRequest true "CSV import payload"
// @Success 200 {object} contacts.ImportContactsResult
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts/import [post]
func (h *Handlers) ImportContacts(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	var req contacts.ImportContactsRequest
	if !decodeJSONRequest(w, r, &req) {
		return
	}

	if strings.TrimSpace(req.CSVContent) == "" {
		respondError(w, http.StatusBadRequest, "csv_content is required")
		return
	}

	if req.FileName == "" {
		req.FileName = "contacts_import.csv"
	}

	result, err := h.contactsService.ImportCSV(r.Context(), tenantID, schemaName, &req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, result)
}

// GetContact returns a contact by ID
// @Summary Get contact
// @Description Get contact details by ID
// @Tags Contacts
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param contactID path string true "Contact ID"
// @Success 200 {object} contacts.Contact
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts/{contactID} [get]
func (h *Handlers) GetContact(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	contactID := chi.URLParam(r, "contactID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	contact, err := h.contactsService.GetByID(r.Context(), tenantID, schemaName, contactID)
	if err != nil {
		respondError(w, http.StatusNotFound, "Contact not found")
		return
	}

	respondJSON(w, http.StatusOK, contact)
}

// UpdateContact updates a contact
// @Summary Update contact
// @Description Update contact details
// @Tags Contacts
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param contactID path string true "Contact ID"
// @Param request body contacts.UpdateContactRequest true "Updated contact details"
// @Success 200 {object} contacts.Contact
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts/{contactID} [put]
func (h *Handlers) UpdateContact(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	contactID := chi.URLParam(r, "contactID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	var req contacts.UpdateContactRequest
	if !decodeJSONRequest(w, r, &req) {
		return
	}

	contact, err := h.contactsService.Update(r.Context(), tenantID, schemaName, contactID, &req)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, contact)
}

// DeleteContact deactivates a contact
// @Summary Delete contact
// @Description Deactivate a contact (soft delete)
// @Tags Contacts
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param contactID path string true "Contact ID"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts/{contactID} [delete]
func (h *Handlers) DeleteContact(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	contactID := chi.URLParam(r, "contactID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	if err := h.contactsService.Delete(r.Context(), tenantID, schemaName, contactID); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// =============================================================================
// EMAIL HANDLERS
// =============================================================================

// GetSMTPConfig returns the SMTP configuration for a tenant
// @Summary Get SMTP configuration
// @Description Get the SMTP email settings for a tenant
// @Tags Email
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} email.SMTPConfig
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/settings/smtp [get]
func (h *Handlers) GetSMTPConfig(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")

	config, err := h.emailService.GetSMTPConfig(r.Context(), tenantID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to get SMTP config")
		return
	}

	// Do not expose server-owned default details to tenant users. The source
	// marker lets the UI render explicit placeholders while TestSMTP and email
	// delivery continue using the real configuration inside the service.
	if config.IsDefault {
		config.Host = ""
		config.Port = 0
		config.Username = ""
		config.FromEmail = ""
		config.FromName = ""
	}
	// Don't expose password.
	config.Password = ""

	respondJSON(w, http.StatusOK, config)
}

// UpdateSMTPConfig updates the SMTP configuration for a tenant
// @Summary Update SMTP configuration
// @Description Update the SMTP email settings for a tenant
// @Tags Email
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body email.UpdateSMTPConfigRequest true "SMTP settings"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 503 {object} object{error=string} "No master key to encrypt the password"
// @Router /tenants/{tenantID}/settings/smtp [put]
func (h *Handlers) UpdateSMTPConfig(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")

	var req email.UpdateSMTPConfigRequest
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if err := h.emailService.UpdateSMTPConfig(r.Context(), tenantID, &req); err != nil {
		if errors.Is(err, email.ErrPasswordStoreUnavailable) {
			respondError(w, http.StatusServiceUnavailable, email.ErrPasswordStoreUnavailable.Error())
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// TestSMTP tests the SMTP configuration
// @Summary Test SMTP configuration
// @Description Send a test email to verify SMTP settings
// @Tags Email
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body email.TestSMTPRequest true "Test email recipient"
// @Success 200 {object} email.TestSMTPResponse
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/settings/smtp/test [post]
func (h *Handlers) TestSMTP(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")

	var req email.TestSMTPRequest
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.RecipientEmail == "" {
		respondError(w, http.StatusBadRequest, "Recipient email is required")
		return
	}

	result, err := testSMTPWithService(r.Context(), h.emailService, tenantID, req.RecipientEmail)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, result)
}

// GetEmailLog returns the email log for a tenant
// @Summary Get email log
// @Description Get the email sending history for a tenant
// @Tags Email
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param limit query int false "Number of entries to return (default 50)"
// @Success 200 {array} email.EmailLog
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/email-log [get]
func (h *Handlers) GetEmailLog(w http.ResponseWriter, r *http.Request) {
	tenantID := chi.URLParam(r, "tenantID")
	schemaName := h.getSchemaName(r.Context(), tenantID)

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := parseIntParam(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	logs, err := h.emailService.GetEmailLog(r.Context(), schemaName, tenantID, limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to get email log")
		return
	}

	respondJSON(w, http.StatusOK, logs)
}

// =============================================================================
// USER & INVITATION HANDLERS
// =============================================================================

// ListTenantUsers returns all users for a tenant
// @Summary List tenant users
// @Description Get all users who are members of a tenant
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} tenant.TenantUser
// @Failure 403 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users [get]
func (h *Handlers) ListTenantUsers(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")

	// Only admin/owner can list users
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	users, err := h.tenantService.ListTenantUsers(r.Context(), tenantID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list users")
		return
	}

	respondJSON(w, http.StatusOK, users)
}

// ListTenantUserAuthSessions returns refresh-token sessions for one tenant user.
// @Summary List tenant user auth sessions
// @Description List refresh-token sessions for a user who belongs to the tenant. Requires owner or admin role.
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Param include_inactive query bool false "Include revoked and expired sessions"
// @Success 200 {array} auth.RefreshSession
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/sessions [get]
func (h *Handlers) ListTenantUserAuthSessions(w http.ResponseWriter, r *http.Request) {
	_, _, ok := h.authorizeTenantUserAdmin(w, r)
	if !ok {
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	userID := chi.URLParam(r, "userID")
	includeInactive := strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")
	sessions, err := h.refreshSessionService.ListRefreshSessions(r.Context(), userID, includeInactive)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list refresh sessions")
		return
	}

	respondJSON(w, http.StatusOK, sessions)
}

// ListTenantUserSecurityAuditEvents returns auth security audit events for one tenant user.
// @Summary List tenant user security audit events
// @Description List recent auth security events where the tenant user is actor or target. Requires owner or admin role.
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Param limit query int false "Maximum events to return" default(50)
// @Success 200 {array} auth.SecurityAuditEvent
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/security-events [get]
func (h *Handlers) ListTenantUserSecurityAuditEvents(w http.ResponseWriter, r *http.Request) {
	_, _, ok := h.authorizeTenantUserAdmin(w, r)
	if !ok {
		return
	}
	if h.securityAuditService == nil {
		respondError(w, http.StatusInternalServerError, "Security audit service unavailable")
		return
	}

	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 || parsed > 200 {
			respondError(w, http.StatusBadRequest, "Limit must be between 1 and 200")
			return
		}
		limit = parsed
	}

	events, err := h.securityAuditService.ListUserEvents(r.Context(), chi.URLParam(r, "userID"), limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list security audit events")
		return
	}

	respondJSON(w, http.StatusOK, events)
}

// UpdateTenantUserStatus suspends or restores one tenant user's access.
// @Summary Update tenant user status
// @Description Suspend or restore a tenant user's membership. Suspended users cannot log in or refresh tokens for the tenant. Suspending revokes active refresh sessions.
// @Tags Users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Param request body object{is_active=bool} true "Membership status"
// @Success 200 {object} object{status=string,is_active=bool}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/status [put]
func (h *Handlers) UpdateTenantUserStatus(w http.ResponseWriter, r *http.Request) {
	claims, targetRole, ok := h.authorizeTenantUserAdmin(w, r)
	if !ok {
		return
	}

	tenantID := chi.URLParam(r, "tenantID")
	userID := chi.URLParam(r, "userID")
	if userID == claims.UserID {
		respondError(w, http.StatusBadRequest, "Cannot update your own tenant access status")
		return
	}

	var req struct {
		IsActive *bool `json:"is_active"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.IsActive == nil {
		respondError(w, http.StatusBadRequest, "is_active is required")
		return
	}

	current, err := h.tenantService.GetTenantUser(r.Context(), tenantID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, "User not found in tenant")
		return
	}
	if !*req.IsActive && h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	if err := h.tenantService.SetTenantUserActive(r.Context(), tenantID, userID, *req.IsActive); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !*req.IsActive {
		if err := h.refreshSessionService.RevokeAllRefreshSessions(r.Context(), userID); err != nil {
			respondError(w, http.StatusInternalServerError, "Failed to revoke refresh sessions")
			return
		}
	}

	targetEmail := h.userEmailForAudit(r.Context(), userID)
	securityAction := auth.SecurityAuditActionTenantAccessSuspended
	if *req.IsActive {
		securityAction = auth.SecurityAuditActionTenantAccessRestored
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       securityAction,
		TargetUserID: userID,
		TargetEmail:  targetEmail,
		Metadata: map[string]string{
			"tenant_id":       tenantID,
			"previous_active": strconv.FormatBool(current.IsActive),
			"new_active":      strconv.FormatBool(*req.IsActive),
		},
	})
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionUserStatusUpdated,
		TargetType:  tenant.AuditTargetUser,
		TargetID:    userID,
		TargetEmail: targetEmail,
		Metadata: map[string]string{
			"role":            targetRole,
			"previous_active": strconv.FormatBool(current.IsActive),
			"new_active":      strconv.FormatBool(*req.IsActive),
		},
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"status": "updated", "is_active": *req.IsActive})
}

// RevokeTenantUserAuthSession revokes one refresh-token session for a tenant user.
// @Summary Revoke tenant user auth session
// @Description Revoke one active refresh-token session for a user who belongs to the tenant. Requires owner or admin role.
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Param sessionID path string true "Refresh session ID"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/sessions/{sessionID} [delete]
func (h *Handlers) RevokeTenantUserAuthSession(w http.ResponseWriter, r *http.Request) {
	claims, targetRole, ok := h.authorizeTenantUserAdmin(w, r)
	if !ok {
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	tenantID := chi.URLParam(r, "tenantID")
	userID := chi.URLParam(r, "userID")
	sessionID := strings.TrimSpace(chi.URLParam(r, "sessionID"))
	if sessionID == "" {
		respondError(w, http.StatusBadRequest, "Session id is required")
		return
	}

	if err := h.refreshSessionService.RevokeRefreshSessionByID(r.Context(), userID, sessionID); err != nil {
		if errors.Is(err, auth.ErrRefreshSessionInvalid) {
			respondError(w, http.StatusNotFound, "Refresh session not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh session")
		return
	}
	targetEmail := h.userEmailForAudit(r.Context(), userID)
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       auth.SecurityAuditActionSessionRevoked,
		TargetUserID: userID,
		TargetEmail:  targetEmail,
		Metadata: map[string]string{
			"tenant_id":  tenantID,
			"session_id": sessionID,
		},
	})
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionUserSessionRevoked,
		TargetType:  tenant.AuditTargetUser,
		TargetID:    userID,
		TargetEmail: targetEmail,
		Metadata: map[string]string{
			"role":       targetRole,
			"session_id": sessionID,
		},
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// RevokeTenantUserAuthSessions revokes all refresh-token sessions for a tenant user.
// @Summary Revoke all tenant user auth sessions
// @Description Revoke every active refresh-token session for a user who belongs to the tenant. Requires owner or admin role.
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/sessions [delete]
func (h *Handlers) RevokeTenantUserAuthSessions(w http.ResponseWriter, r *http.Request) {
	claims, targetRole, ok := h.authorizeTenantUserAdmin(w, r)
	if !ok {
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	tenantID := chi.URLParam(r, "tenantID")
	userID := chi.URLParam(r, "userID")
	if err := h.refreshSessionService.RevokeAllRefreshSessions(r.Context(), userID); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh sessions")
		return
	}
	targetEmail := h.userEmailForAudit(r.Context(), userID)
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       auth.SecurityAuditActionAllSessionsRevoked,
		TargetUserID: userID,
		TargetEmail:  targetEmail,
		Metadata: map[string]string{
			"tenant_id": tenantID,
		},
	})
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionUserSessionsRevoked,
		TargetType:  tenant.AuditTargetUser,
		TargetID:    userID,
		TargetEmail: targetEmail,
		Metadata: map[string]string{
			"role": targetRole,
		},
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *Handlers) authorizeTenantUserAdmin(w http.ResponseWriter, r *http.Request) (*auth.Claims, string, bool) {
	claims, _ := auth.GetClaims(r.Context())
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return nil, "", false
	}

	tenantID := chi.URLParam(r, "tenantID")
	userID := strings.TrimSpace(chi.URLParam(r, "userID"))
	if userID == "" {
		respondError(w, http.StatusBadRequest, "User id is required")
		return nil, "", false
	}

	membership, err := h.tenantService.GetTenantUser(r.Context(), tenantID, userID)
	if err != nil || membership.Role == auth.RoleAgent {
		respondError(w, http.StatusNotFound, "User not found in tenant")
		return nil, "", false
	}

	return claims, membership.Role, true
}

// ListTenantAuditEvents returns tenant administration audit events
// @Summary List tenant audit events
// @Description Get recent tenant administration audit events
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param limit query int false "Maximum events to return" default(50)
// @Success 200 {array} tenant.TenantAuditEvent
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/audit-events [get]
func (h *Handlers) ListTenantAuditEvents(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")

	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 || parsed > 200 {
			respondError(w, http.StatusBadRequest, "Limit must be between 1 and 200")
			return
		}
		limit = parsed
	}

	events, err := h.tenantService.ListTenantAuditEvents(r.Context(), tenantID, limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list audit events")
		return
	}

	respondJSON(w, http.StatusOK, events)
}

// RemoveTenantUser removes a user from a tenant
// @Summary Remove user from tenant
// @Description Remove a user from the tenant organization
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID} [delete]
func (h *Handlers) RemoveTenantUser(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")
	userID := chi.URLParam(r, "userID")

	// Only admin/owner can remove users
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	// Prevent self-removal
	if userID == claims.UserID {
		respondError(w, http.StatusBadRequest, "Cannot remove yourself from the organization")
		return
	}

	previousRole, _ := h.tenantService.GetUserRole(r.Context(), tenantID, userID)
	if err := h.tenantService.RemoveTenantUser(r.Context(), tenantID, userID); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionUserRemoved,
		TargetType:  tenant.AuditTargetUser,
		TargetID:    userID,
		Metadata: map[string]string{
			"previous_role": previousRole,
		},
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// UpdateTenantUserRole updates a user's role in the tenant
// @Summary Update user role
// @Description Update a user's role in the tenant organization
// @Tags Users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param userID path string true "User ID"
// @Param request body object{role=string} true "New role"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /tenants/{tenantID}/users/{userID}/role [put]
func (h *Handlers) UpdateTenantUserRole(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")
	userID := chi.URLParam(r, "userID")

	// Only admin/owner can update roles
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	if userID == claims.UserID {
		respondError(w, http.StatusBadRequest, "Cannot update your own role")
		return
	}

	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Role == "" {
		respondError(w, http.StatusBadRequest, "Role is required")
		return
	}

	previousRole, _ := h.tenantService.GetUserRole(r.Context(), tenantID, userID)
	if err := h.tenantService.UpdateTenantUserRole(r.Context(), tenantID, userID, req.Role); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionUserRoleUpdated,
		TargetType:  tenant.AuditTargetUser,
		TargetID:    userID,
		Metadata: map[string]string{
			"previous_role": previousRole,
			"new_role":      req.Role,
		},
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// CreateInvitation creates a new invitation to join a tenant
// @Summary Create invitation
// @Description Invite a user to join the tenant organization
// @Tags Invitations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body tenant.CreateInvitationRequest true "Invitation details"
// @Success 201 {object} object{id=string,tenant_id=string,email=string,role=string,invited_by=string,expires_at=string,created_at=string,email_sent=bool,invite_url=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /tenants/{tenantID}/invitations [post]
func (h *Handlers) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")

	// Only admin/owner can invite users
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Email == "" || req.Role == "" {
		respondError(w, http.StatusBadRequest, "Email and role are required")
		return
	}

	invitation, err := h.tenantService.CreateInvitation(r.Context(), tenantID, claims.UserID, &tenant.CreateInvitationRequest{
		Email: req.Email,
		Role:  req.Role,
	})
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionInvitationCreated,
		TargetType:  tenant.AuditTargetInvitation,
		TargetID:    invitation.ID,
		TargetEmail: invitation.Email,
		Metadata: map[string]string{
			"role": invitation.Role,
		},
	}) {
		return
	}

	// Token is json:"-", so the link is built here and only returned when it could not be emailed.
	inviteURL, emailSent := h.deliverInvitation(r.Context(), tenantID, invitation)
	resp := struct {
		*tenant.UserInvitation
		EmailSent bool   `json:"email_sent"`
		InviteURL string `json:"invite_url,omitempty"`
	}{UserInvitation: invitation, EmailSent: emailSent}
	if !emailSent {
		resp.InviteURL = inviteURL
	}
	respondJSON(w, http.StatusCreated, resp)
}

// deliverInvitation emails the invite link when SMTP and the base URL are configured.
// It never fails the invitation: a send error is logged and the email_log row records it.
func (h *Handlers) deliverInvitation(ctx context.Context, tenantID string, inv *tenant.UserInvitation) (string, bool) {
	relPath := "/invite?token=" + url.QueryEscape(inv.Token)
	if h.emailService == nil || strings.TrimSpace(h.passwordResetBaseURL) == "" {
		return relPath, false
	}
	inviteURL, err := buildInvitationURL(h.passwordResetBaseURL, inv.Token)
	if err != nil {
		log.Printf("Invitation URL not built for tenant %s: %v", tenantID, err)
		return relPath, false
	}
	smtpConfig, err := h.emailService.GetSMTPConfig(ctx, tenantID)
	if err != nil || smtpConfig == nil || !smtpConfig.IsConfigured() {
		return inviteURL, false
	}

	firmName := "Linchpin"
	if t, err := h.tenantService.GetTenant(ctx, tenantID); err == nil && strings.TrimSpace(t.Name) != "" {
		firmName = t.Name
	}
	esc := html.EscapeString
	subject := fmt.Sprintf("You're invited to join %s on Linchpin", firmName)
	bodyText := fmt.Sprintf("You've been invited to join %s on Linchpin as %s.\n\nAccept your invitation:\n%s\n\nThis link expires in 7 days.\n\nIf you weren't expecting this, ignore this email.", firmName, inv.Role, inviteURL)
	bodyHTML := fmt.Sprintf("<p>You've been invited to join <strong>%s</strong> on Linchpin as <strong>%s</strong>.</p><p><a href=\"%s\">Accept your invitation</a></p><p>This link expires in 7 days.</p><p>If you weren't expecting this, ignore this email.</p>", esc(firmName), esc(inv.Role), esc(inviteURL))

	schemaName := h.getSchemaName(ctx, tenantID)
	if _, err := h.emailService.SendEmail(ctx, schemaName, tenantID, "invitation", email.Message{To: inv.Email, Subject: subject, Text: bodyText, HTML: bodyHTML}); err != nil {
		log.Printf("Failed to send invitation email for tenant %s: %v", tenantID, err)
		return inviteURL, false
	}
	return inviteURL, true
}

// ListInvitations returns pending invitations for a tenant
// @Summary List invitations
// @Description Get all pending invitations for a tenant
// @Tags Invitations
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} tenant.UserInvitation
// @Failure 403 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/invitations [get]
func (h *Handlers) ListInvitations(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")

	// Only admin/owner can view invitations
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	invitations, err := h.tenantService.ListInvitations(r.Context(), tenantID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list invitations")
		return
	}

	respondJSON(w, http.StatusOK, invitations)
}

// RevokeInvitation revokes a pending invitation
// @Summary Revoke invitation
// @Description Revoke a pending invitation
// @Tags Invitations
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param invitationID path string true "Invitation ID"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /tenants/{tenantID}/invitations/{invitationID} [delete]
func (h *Handlers) RevokeInvitation(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetClaims(r.Context())
	tenantID := chi.URLParam(r, "tenantID")
	invitationID := chi.URLParam(r, "invitationID")

	// Only admin/owner can revoke invitations
	if !auth.CanManageUsers(claims.Role) {
		respondError(w, http.StatusForbidden, "Permission denied")
		return
	}

	if err := h.tenantService.RevokeInvitation(r.Context(), tenantID, invitationID); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionInvitationRevoked,
		TargetType:  tenant.AuditTargetInvitation,
		TargetID:    invitationID,
	}) {
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *Handlers) recordTenantAuditEvent(w http.ResponseWriter, r *http.Request, event *tenant.TenantAuditEvent) bool {
	if err := h.tenantService.RecordTenantAuditEvent(r.Context(), event); err != nil {
		log.Printf("Failed to record tenant audit event for tenant %s action %s: %v", event.TenantID, event.Action, err)
		respondError(w, http.StatusInternalServerError, "Failed to record tenant audit event")
		return false
	}
	return true
}

// GetInvitationByToken retrieves invitation details by token
// @Summary Get invitation by token
// @Description Get invitation details for the invitation acceptance page
// @Tags Invitations
// @Produce json
// @Param token path string true "Invitation token"
// @Success 200 {object} tenant.UserInvitation
// @Failure 400 {object} object{error=string}
// @Router /invitations/{token} [get]
func (h *Handlers) GetInvitationByToken(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")

	invitation, err := h.tenantService.GetInvitationByToken(r.Context(), token)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, invitation)
}

// AcceptInvitation accepts an invitation and joins the tenant
// @Summary Accept invitation
// @Description Accept an invitation to join a tenant organization
// @Tags Invitations
// @Accept json
// @Produce json
// @Param request body tenant.AcceptInvitationRequest true "Acceptance details"
// @Success 200 {object} tenant.TenantMembership
// @Failure 400 {object} object{error=string}
// @Router /invitations/accept [post]
func (h *Handlers) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password,omitempty"`
		Name     string `json:"name,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Token == "" {
		respondError(w, http.StatusBadRequest, "Token is required")
		return
	}

	membership, err := h.tenantService.AcceptInvitation(r.Context(), &tenant.AcceptInvitationRequest{
		Token:    req.Token,
		Password: req.Password,
		Name:     req.Name,
	})
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	membership.Tenant = *visibleTenant(&membership.Tenant)
	respondJSON(w, http.StatusOK, membership)
}

// =============================================================================
// ABSENCE / LEAVE MANAGEMENT HANDLERS
// =============================================================================
