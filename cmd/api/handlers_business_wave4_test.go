package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/lawyerlabs/linchpin/internal/contacts"
)

func wave4Request(method, path string, body any, params map[string]string) *http.Request {
	req := makeAuthenticatedRequest(method, path, body, createTestClaims("user-1", "test@example.com", "tenant-1", "owner"))
	req = withURLParams(req, params)
	return req
}

func wave4RawRequest(method, path, body string, params map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req = withURLParams(req, params)
	req = req.WithContext(contextWithClaims(req.Context(), createTestClaims("user-1", "test@example.com", "tenant-1", "owner")))
	return req
}

func TestBusinessWave4ContactBranches(t *testing.T) {
	t.Run("list contacts repository error", func(t *testing.T) {
		h, tenantRepo, contactsRepo := setupContactsTestHandlers()
		tenantRepo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
		contactsRepo.listErr = errors.New("list contacts failed")

		rr := httptest.NewRecorder()
		h.ListContacts(rr, wave4Request(http.MethodGet, "/tenants/tenant-1/contacts?search=acme&type=SUPPLIER", nil, map[string]string{"tenantID": "tenant-1"}))

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to list contacts")
	})

	t.Run("create contact service error", func(t *testing.T) {
		h, tenantRepo, contactsRepo := setupContactsTestHandlers()
		tenantRepo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
		contactsRepo.createErr = errors.New("contact duplicate")

		rr := httptest.NewRecorder()
		h.CreateContact(rr, wave4Request(http.MethodPost, "/tenants/tenant-1/contacts", contacts.CreateContactRequest{
			Name:        "Duplicate Customer",
			ContactType: contacts.ContactTypeCustomer,
		}, map[string]string{"tenantID": "tenant-1"}))

		assert.Equal(t, http.StatusBadRequest, rr.Code)
		assert.Contains(t, rr.Body.String(), "contact duplicate")
	})

	t.Run("import contacts invalid json", func(t *testing.T) {
		h, tenantRepo, _ := setupContactsTestHandlers()
		tenantRepo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")

		rr := httptest.NewRecorder()
		h.ImportContacts(rr, wave4RawRequest(http.MethodPost, "/tenants/tenant-1/contacts/import", "{", map[string]string{"tenantID": "tenant-1"}))

		assert.Equal(t, http.StatusBadRequest, rr.Code)
		assert.Contains(t, rr.Body.String(), "Invalid request body")
	})
}
