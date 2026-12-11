import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import Decimal from "decimal.js";
const publicEnv = vi.hoisted(() => ({
  PUBLIC_API_URL: 'http://localhost:8080' as string | undefined,
  PUBLIC_DEMO_MODE: undefined as string | undefined
}));
vi.mock('$app/env/public', () => publicEnv);
import { api, buildQuery, getApiBase } from "#lib/api.ts";
import { HttpError } from "#lib/errors.ts";

// Mock fetch globally for API tests
const mockFetch = vi.fn();
vi.stubGlobal("fetch", mockFetch);

function mockJsonResponse(payload: unknown = {}, status = 200) {
  mockFetch.mockResolvedValueOnce({
    ok: true,
    status,
    json: async () => payload,
  });
}

describe("API Client - Core Functionality", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api.clearTokens();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  describe("Token Management", () => {
    it("should start without authentication", () => {
      expect(api.isAuthenticated).toBe(false);
    });

    it("should set tokens correctly", () => {
      api.setTokens("access-token-123", "refresh-token-456");
      expect(api.isAuthenticated).toBe(true);
    });

    it("should clear tokens correctly", () => {
      api.setTokens("access-token-123", "refresh-token-456");
      api.clearTokens();
      expect(api.isAuthenticated).toBe(false);
    });

    it("should logout correctly", () => {
      api.setTokens("access-token-123", "refresh-token-456");
      api.logout();
      expect(api.isAuthenticated).toBe(false);
    });
  });

  describe("API helpers", () => {
    it("should normalize API base URLs without a protocol", () => {

      const previousApiUrl = publicEnv.PUBLIC_API_URL;
      publicEnv.PUBLIC_API_URL = "api.example.com";

      expect(getApiBase()).toBe("https://api.example.com");

      publicEnv.PUBLIC_API_URL = previousApiUrl;
    });

    it("should return an empty query for skipped filter values", () => {
      expect(buildQuery()).toBe("");
      expect(buildQuery({ status: "", from: null, to: undefined })).toBe("");
    });
  });

  describe("Authentication Endpoints", () => {
    it("should register a new user", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          id: "user-123",
          email: "test@example.com",
          name: "Test User",
        }),
      });

      const result = await api.register(
        "test@example.com",
        "password123",
        "Test User",
      );

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/auth/register"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            email: "test@example.com",
            password: "password123",
            name: "Test User",
          }),
        }),
      );
      expect(result.email).toBe("test@example.com");
    });

    it("should login and set tokens", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          access_token: "access-123",
          refresh_token: "refresh-456",
          token_type: "Bearer",
          expires_in: 3600,
          user: { id: "user-123", email: "test@example.com", name: "Test" },
        }),
      });

      const result = await api.login("test@example.com", "password");

      expect(result.access_token).toBe("access-123");
      expect(api.isAuthenticated).toBe(true);
    });

    it("should login with tenant ID", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          access_token: "access-123",
          refresh_token: "refresh-456",
          token_type: "Bearer",
          expires_in: 3600,
          user: { id: "user-123", email: "test@example.com", name: "Test" },
        }),
      });

      await api.login("test@example.com", "password", false, "tenant-id-123");

      expect(mockFetch).toHaveBeenCalledWith(
        expect.any(String),
        expect.objectContaining({
          body: JSON.stringify({
            email: "test@example.com",
            password: "password",
            tenant_id: "tenant-id-123",
          }),
        }),
      );
    });
  });

  describe("Error Handling", () => {
    it("should throw error on failed request", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status: 400,
        json: async () => ({ error: "Invalid request" }),
      });

      await expect(api.register("bad@email", "pass", "Name")).rejects.toThrow(
        "Invalid request",
      );
    });

    it("should throw generic error if no error message", async () => {
      vi.useFakeTimers();

      // Mock 4 responses (initial + 3 retries) for 5xx error with retry logic
      const errorResponse = {
        ok: false,
        status: 500,
        json: async () => ({}),
      };
      mockFetch
        .mockResolvedValueOnce(errorResponse)
        .mockResolvedValueOnce(errorResponse)
        .mockResolvedValueOnce(errorResponse)
        .mockResolvedValueOnce(errorResponse);

      const request = api.register("bad@email", "pass", "Name");
      const assertion = expect(request).rejects.toThrow("Request failed");

      await vi.runAllTimersAsync();

      await assertion;
      expect(mockFetch).toHaveBeenCalledTimes(4);
    });

    it("should return an empty object for successful non-JSON responses", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 204,
        json: async () => {
          throw new Error("empty response");
        },
      });

      await expect(api.getCurrentUser()).resolves.toEqual({});
    });

    it("should throw the status for failed non-JSON responses", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status: 418,
        json: async () => {
          throw new Error("not json");
        },
      });

      await expect(api.getCurrentUser()).rejects.toThrow(
        "Request failed with status 418",
      );
    });

    it("should throw the defensive retry guard when configured with no attempts", async () => {
      const request = (
        api as unknown as {
          request<T>(
            method: string,
            path: string,
            body: unknown,
            skipAuth: boolean,
            retryConfig: { maxRetries: number; baseDelayMs: number; maxDelayMs: number },
          ): Promise<T>;
        }
      ).request("GET", "/api/v1/me", undefined, false, {
        maxRetries: -1,
        baseDelayMs: 0,
        maxDelayMs: 0,
      });

      await expect(request).rejects.toThrow("Request failed after retries");
    });
  });

  describe("Decimal Parsing", () => {
    it("should parse decimal strings in response", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          amount: "1234.56",
          name: "Test Contact",
          lines: [{ total: "100.00" }, { total: "200.50" }],
        }),
      });

      api.setTokens("token", "refresh");
      const result = (await api.getContact(
        "tenant-123",
        "contact-456",
      )) as unknown as { amount: Decimal; lines: Array<{ total: Decimal }> };

      expect(result.amount).toBeInstanceOf(Decimal);
      expect(result.amount.toString()).toBe("1234.56");
      expect(result.lines[0].total).toBeInstanceOf(Decimal);
    });

    it("keeps numeric identifier and code fields as strings", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [
          {
            id: "con-1",
            tenant_id: "tenant-123",
            code: "1000",
            name: "Acme",
            contact_type: "CUSTOMER",
          },
        ],
      });

      api.setTokens("token", "refresh");
      const result = await api.listContacts("tenant-123");

      expect(result[0].code).toBe("1000");
      expect(result[0].code).not.toBeInstanceOf(Decimal);
    });
  });

  describe("User Endpoints", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
    });

    it("should get current user", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          id: "user-123",
          email: "test@example.com",
          name: "Test",
          created_at: "2024-01-01",
        }),
      });

      const result = await api.getCurrentUser();

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/me"),
        expect.objectContaining({
          method: "GET",
          headers: expect.objectContaining({
            Authorization: "Bearer valid-token",
          }),
        }),
      );
      expect(result.email).toBe("test@example.com");
    });

    it("should get user tenants", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [
          {
            tenant: { id: "tenant-1", name: "Tenant One" },
            role: "admin",
            is_default: true,
          },
        ],
      });

      const result = await api.getMyTenants();

      expect(result).toHaveLength(1);
      expect(result[0].role).toBe("admin");
    });
  });

  describe("Tenant Endpoints", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
    });

    it("should create tenant", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 201,
        json: async () => ({
          id: "tenant-new",
          name: "New Tenant",
          slug: "new-tenant",
        }),
      });

      const result = await api.createTenant("New Tenant", "new-tenant");

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/tenants"),
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining("New Tenant"),
        }),
      );
      expect(result.name).toBe("New Tenant");
    });

    it("should get tenant", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "tenant-123", name: "My Tenant" }),
      });

      const result = await api.getTenant("tenant-123");

      expect(result.id).toBe("tenant-123");
    });

    it("should update tenant", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "tenant-123", name: "Updated Tenant" }),
      });

      const result = await api.updateTenant("tenant-123", {
        name: "Updated Tenant",
      });

      expect(result.name).toBe("Updated Tenant");
    });

    it("should complete onboarding", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ success: true }),
      });

      const result = await api.completeOnboarding("tenant-123");

      expect(result.success).toBe(true);
    });

    it("should list starter templates", async () => {
      mockJsonResponse([{ key: "corp", name: "Corporate", reviewed: false, practice_areas: ["10"] }]);

      const result = await api.listStarterTemplates("tenant-123");

      expect(mockFetch.mock.calls[0][0]).toContain("/api/v1/tenants/tenant-123/starter-templates");
      expect(mockFetch.mock.calls[0][1].method).toBe("GET");
      expect(result[0].key).toBe("corp");
    });

    it("should start the OpenRouter sign-in with the data-sharing agreement and cookies", async () => {
      mockJsonResponse({ authorization_url: "https://openrouter.ai/auth?code_challenge=x" });

      await api.startOpenRouterConnect("tenant-123");

      const [url, init] = mockFetch.mock.calls[0];
      expect(url).toContain("/api/v1/tenants/tenant-123/credentials/openrouter/connect/start");
      expect(init.method).toBe("POST");
      expect(init.credentials).toBe("include");
      expect(JSON.parse(init.body)).toEqual({ acknowledge_data_sharing: true });
    });

    it("should install a starter template by key", async () => {
      mockJsonResponse({ board: { id: "b1", name: "Corporate" }, columns: [], template: { id: "t1", name: "Intake" } }, 201);

      const result = await api.installStarterTemplate("tenant-123", "corp");

      expect(mockFetch.mock.calls[0][0]).toContain("/api/v1/tenants/tenant-123/starter-templates/corp/install");
      expect(mockFetch.mock.calls[0][1].method).toBe("POST");
      expect(result.board.id).toBe("b1");
    });

    it("should update the current user's profile with PUT /me", async () => {
      mockJsonResponse({ id: "u1", email: "user@example.test", name: "Synthetic User", license_type: "lawyer" });

      await api.updateCurrentUser({ name: "Synthetic User", license_type: "lawyer" });

      expect(mockFetch.mock.calls[0][0]).toMatch(/\/api\/v1\/me$/);
      expect(mockFetch.mock.calls[0][1].method).toBe("PUT");
      expect(JSON.parse(mockFetch.mock.calls[0][1].body)).toEqual({ name: "Synthetic User", license_type: "lawyer" });
    });


    it("should list tenant audit events", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [
          {
            id: "audit-1",
            action: "user_role_updated",
            target_type: "user",
            target_id: "user-2",
            metadata: { new_role: "accountant" },
          },
        ],
      });

      const result = await api.listTenantAuditEvents("tenant-123", 25);

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/audit-events?limit=25",
        ),
        expect.objectContaining({ method: "GET" }),
      );
      expect(result[0].action).toBe("user_role_updated");
    });

    it("should list tenant users", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [
          {
            tenant_id: "tenant-123",
            user_id: "user-1",
            role: "owner",
            is_default: true,
            created_at: "2026-03-12T10:00:00Z",
          },
        ],
      });

      const result = await api.listTenantUsers("tenant-123");

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/tenants/tenant-123/users"),
        expect.objectContaining({ method: "GET" }),
      );
      expect(result[0].role).toBe("owner");
    });

    it("should update and remove tenant users", async () => {
      mockFetch
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "updated" }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "removed" }),
        });

      await api.updateTenantUserRole("tenant-123", "user-2", "accountant");
      await api.removeTenantUser("tenant-123", "user-2");

      expect(mockFetch).toHaveBeenNthCalledWith(
        1,
        expect.stringContaining("/api/v1/tenants/tenant-123/users/user-2/role"),
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ role: "accountant" }),
        }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        2,
        expect.stringContaining("/api/v1/tenants/tenant-123/users/user-2"),
        expect.objectContaining({ method: "DELETE" }),
      );
    });

    it("should manage tenant user security controls", async () => {
      mockFetch
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "updated", is_active: false }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => [
            {
              id: "session-1",
              user_id: "user-2",
              created_at: "2026-03-12T10:00:00Z",
              expires_at: "2026-03-13T10:00:00Z",
            },
          ],
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "revoked" }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "revoked" }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => [
            {
              id: "token-1",
              tenant_id: "tenant-123",
              user_id: "user-2",
              name: "Automation",
              token_prefix: "oa_live",
              created_at: "2026-03-12T10:00:00Z",
            },
          ],
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "revoked" }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => [
            {
              id: "event-1",
              action: "api_token_revoked",
              target_user_id: "user-2",
              metadata: { token_id: "token-1" },
              created_at: "2026-03-12T10:00:00Z",
            },
          ],
        });

      await api.updateTenantUserStatus("tenant-123", "user-2", false);
      const sessions = await api.listTenantUserAuthSessions(
        "tenant-123",
        "user-2",
        true,
      );
      await api.revokeTenantUserAuthSession(
        "tenant-123",
        "user-2",
        "session-1",
      );
      await api.revokeTenantUserAuthSessions("tenant-123", "user-2");
      const tokens = await api.listTenantUserAPITokens("tenant-123", "user-2");
      await api.revokeTenantUserAPIToken("tenant-123", "user-2", "token-1");
      const events = await api.listTenantUserSecurityAuditEvents(
        "tenant-123",
        "user-2",
        25,
      );

      expect(mockFetch).toHaveBeenNthCalledWith(
        1,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/status",
        ),
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ is_active: false }),
        }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        2,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/sessions?include_inactive=true",
        ),
        expect.objectContaining({ method: "GET" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        3,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/sessions/session-1",
        ),
        expect.objectContaining({ method: "DELETE" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        4,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/sessions",
        ),
        expect.objectContaining({ method: "DELETE" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        5,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/api-tokens",
        ),
        expect.objectContaining({ method: "GET" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        6,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/api-tokens/token-1",
        ),
        expect.objectContaining({ method: "DELETE" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        7,
        expect.stringContaining(
          "/api/v1/tenants/tenant-123/users/user-2/security-events?limit=25",
        ),
        expect.objectContaining({ method: "GET" }),
      );
      expect(sessions[0].id).toBe("session-1");
      expect(tokens[0].token_prefix).toBe("oa_live");
      expect(events[0].action).toBe("api_token_revoked");
    });

    it("should manage tenant invitations", async () => {
      mockFetch
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => [
            {
              id: "inv-1",
              tenant_id: "tenant-123",
              email: "new@example.com",
              role: "viewer",
              invited_by: "user-1",
              expires_at: "2026-03-19T10:00:00Z",
              created_at: "2026-03-12T10:00:00Z",
            },
          ],
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 201,
          json: async () => ({
            id: "inv-2",
            tenant_id: "tenant-123",
            email: "accountant@example.com",
            role: "accountant",
          }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 200,
          json: async () => ({ status: "revoked" }),
        });

      const invitations = await api.listInvitations("tenant-123");
      const invitation = await api.createInvitation("tenant-123", {
        email: "accountant@example.com",
        role: "accountant",
      });
      await api.revokeInvitation("tenant-123", "inv-1");

      expect(mockFetch).toHaveBeenNthCalledWith(
        1,
        expect.stringContaining("/api/v1/tenants/tenant-123/invitations"),
        expect.objectContaining({ method: "GET" }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        2,
        expect.stringContaining("/api/v1/tenants/tenant-123/invitations"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            email: "accountant@example.com",
            role: "accountant",
          }),
        }),
      );
      expect(mockFetch).toHaveBeenNthCalledWith(
        3,
        expect.stringContaining("/api/v1/tenants/tenant-123/invitations/inv-1"),
        expect.objectContaining({ method: "DELETE" }),
      );
      expect(invitations[0].email).toBe("new@example.com");
      expect(invitation.role).toBe("accountant");
    });



































  });

  describe("Contact Endpoints", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
    });

    it("should list contacts", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ id: "contact-1", name: "Customer A" }],
      });

      const result = await api.listContacts("tenant-123");

      expect(result).toHaveLength(1);
    });

    it("should list contacts with filters", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [],
      });

      await api.listContacts("tenant-123", {
        type: "CUSTOMER",
        active_only: true,
        search: "test",
      });

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringMatching(/type=CUSTOMER.*active_only=true.*search=test/),
        expect.any(Object),
      );
    });

    it("should create contact", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 201,
        json: async () => ({ id: "contact-new", name: "New Customer" }),
      });

      const result = await api.createContact("tenant-123", {
        name: "New Customer",
        contact_type: "CUSTOMER",
      });

      expect(result.name).toBe("New Customer");
    });

    it("should import contacts", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          file_name: "contacts.csv",
          rows_processed: 2,
          contacts_created: 1,
          rows_skipped: 1,
          errors: [
            { row: 3, name: "Duplicate Customer", message: "duplicate name" },
          ],
        }),
      });

      const result = await api.importContacts("tenant-123", {
        file_name: "contacts.csv",
        csv_content: "name,email\nCustomer A,a@example.com\n",
      });

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/tenants/tenant-123/contacts/import"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            file_name: "contacts.csv",
            csv_content: "name,email\nCustomer A,a@example.com\n",
          }),
        }),
      );
      expect(result.contacts_created).toBe(1);
      expect(result.errors?.[0].row).toBe(3);
    });

    it("should get contact", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "contact-1", name: "Customer A" }),
      });

      const result = await api.getContact("tenant-123", "contact-1");

      expect(result.id).toBe("contact-1");
    });

    it("should update contact", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "contact-1", name: "Updated Customer" }),
      });

      const result = await api.updateContact("tenant-123", "contact-1", {
        name: "Updated Customer",
      });

      expect(result.name).toBe("Updated Customer");
    });

    it("should delete contact", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "deleted" }),
      });

      const result = await api.deleteContact("tenant-123", "contact-1");

      expect(result.status).toBe("deleted");
    });
  });

  describe("Email Endpoints", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
    });

    it("should get SMTP config", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ smtp_host: "smtp.example.com", smtp_port: "587" }),
      });

      const result = await api.getSMTPConfig("tenant-123");

      expect(result.smtp_host).toBe("smtp.example.com");
    });

    it("should update SMTP config", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "updated" }),
      });

      const result = await api.updateSMTPConfig("tenant-123", {
        smtp_host: "smtp.new.com",
        smtp_port: 587,
        smtp_username: "user",
        smtp_from_email: "from@example.com",
        smtp_from_name: "From Name",
        smtp_use_tls: true,
      });

      expect(result.status).toBe("updated");
    });

    it("should test SMTP", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ success: true, message: "Email sent" }),
      });

      const result = await api.testSMTP("tenant-123", "test@example.com");

      expect(result.success).toBe(true);
    });

    it("should get email log", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ id: "log-1", status: "SENT" }],
      });

      const result = await api.getEmailLog("tenant-123", 25);

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("limit=25"),
        expect.any(Object),
      );
    });




  });

  describe("Plugin Endpoints", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
      if (typeof window !== "undefined") {
        window.history.pushState({}, "", "/");
      }
    });

    it("should list plugin registries", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ id: "reg-1", name: "Official" }],
      });

      const result = await api.listPluginRegistries();

      expect(result).toHaveLength(1);
    });

    it("should add plugin registry", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 201,
        json: async () => ({ id: "reg-new", name: "Custom" }),
      });

      const result = await api.addPluginRegistry(
        "Custom",
        "https://plugins.example.com",
        "Custom registry",
      );

      expect(result.name).toBe("Custom");
    });

    it("should remove plugin registry", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "removed" }),
      });

      const result = await api.removePluginRegistry("reg-1");

      expect(result.status).toBe("removed");
    });

    it("should sync plugin registry", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "synced" }),
      });

      const result = await api.syncPluginRegistry("reg-1");

      expect(result.status).toBe("synced");
    });

    it("should list plugins", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ id: "plugin-1", name: "test-plugin" }],
      });

      const result = await api.listPlugins();

      expect(result).toHaveLength(1);
    });

    it("should search plugins", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ plugin: { name: "test" }, registry: "official" }],
      });

      const result = await api.searchPlugins("test");

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("q=test"),
        expect.any(Object),
      );
    });

    it("should get plugin permissions", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          "read:invoices": { name: "Read Invoices", risk: "low" },
        }),
      });

      const result = await api.getPluginPermissions();

      expect(result).toBeDefined();
    });

    it("should send tenant context for admin plugin permissions from tenant pages", async () => {
      window.history.pushState({}, "", "/settings/plugins?tenant=tenant-123");
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          "read:invoices": { name: "Read Invoices", risk: "low" },
        }),
      });

      await api.getPluginPermissions();

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/admin/plugins/permissions"),
        expect.objectContaining({
          headers: expect.objectContaining({
            Authorization: "Bearer valid-token",
            "X-Tenant-ID": "tenant-123",
          }),
        }),
      );
    });

    it("should skip tenant context when no browser window is available", async () => {
      const originalWindow = globalThis.window;
      vi.stubGlobal("window", undefined);
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({}),
      });

      try {
        await api.getPluginPermissions();
      } finally {
        vi.stubGlobal("window", originalWindow);
      }

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/admin/plugins/permissions"),
        expect.objectContaining({
          headers: expect.not.objectContaining({
            "X-Tenant-ID": expect.any(String),
          }),
        }),
      );
    });

    it("should skip tenant context when the current browser URL is malformed", async () => {
      const OriginalURL = globalThis.URL;
      vi.stubGlobal(
        "URL",
        class {
          static createObjectURL = OriginalURL.createObjectURL;
          static revokeObjectURL = OriginalURL.revokeObjectURL;

          constructor() {
            throw new Error("bad URL");
          }
        },
      );
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({}),
      });

      try {
        await api.getPluginPermissions();
      } finally {
        vi.stubGlobal("URL", OriginalURL);
      }

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/admin/plugins/permissions"),
        expect.objectContaining({
          headers: expect.not.objectContaining({
            "X-Tenant-ID": expect.any(String),
          }),
        }),
      );
    });

    it("should install plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 201,
        json: async () => ({ id: "plugin-new" }),
      });

      const result = await api.installPlugin("https://github.com/test/plugin");

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/admin/plugins/install"),
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            repository_url: "https://github.com/test/plugin",
          }),
        }),
      );
      expect(result.id).toBe("plugin-new");
    });

    it("should get plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "plugin-1" }),
      });

      const result = await api.getPlugin("plugin-1");

      expect(result.id).toBe("plugin-1");
    });

    it("should uninstall plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "uninstalled" }),
      });

      const result = await api.uninstallPlugin("plugin-1");

      expect(result.status).toBe("uninstalled");
    });

    it("should enable plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "plugin-1", state: "enabled" }),
      });

      const result = await api.enablePlugin("plugin-1", ["read:invoices"]);

      expect(mockFetch).toHaveBeenCalledWith(
        expect.stringContaining("/api/v1/admin/plugins/plugin-1/enable"),
        expect.objectContaining({
          body: JSON.stringify({ granted_permissions: ["read:invoices"] }),
        }),
      );
      expect(result.state).toBe("enabled");
    });

    it("should disable plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "plugin-1", state: "disabled" }),
      });

      const result = await api.disablePlugin("plugin-1");

      expect(result.state).toBe("disabled");
    });

    it("should list tenant plugins", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => [{ id: "tp-1", plugin_id: "plugin-1" }],
      });

      const result = await api.listTenantPlugins("tenant-123");

      expect(result).toHaveLength(1);
    });

    it("should enable tenant plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "tp-new", is_enabled: true }),
      });

      const result = await api.enableTenantPlugin("tenant-123", "plugin-1", {
        key: "value",
      });

      expect(result.is_enabled).toBe(true);
    });

    it("should disable tenant plugin", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ status: "disabled" }),
      });

      const result = await api.disableTenantPlugin("tenant-123", "plugin-1");

      expect(result.status).toBe("disabled");
    });

    it("should get tenant plugin settings", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          plugin_id: "plugin-1",
          settings: { key: "value" },
        }),
      });

      const result = await api.getTenantPluginSettings(
        "tenant-123",
        "plugin-1",
      );

      expect(result.plugin_id).toBe("plugin-1");
    });

    it("should update tenant plugin settings", async () => {
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          plugin_id: "plugin-1",
          settings: { key: "new-value" },
        }),
      });

      const result = await api.updateTenantPluginSettings(
        "tenant-123",
        "plugin-1",
        { key: "new-value" },
      );

      expect(result.settings.key).toBe("new-value");
    });
  });

  describe("Default Query Parameters", () => {
    beforeEach(() => {
      api.setTokens("valid-token", "refresh-token");
    });

    const defaultQueryCases: Array<[string, () => Promise<unknown>, string]> = [
      [
        "tenant plugin enablement without settings",
        () => api.enableTenantPlugin("tenant-123", "plugin-1"),
        "/api/v1/tenants/tenant-123/plugins/plugin-1/enable",
      ],
    ];

    it.each(defaultQueryCases)(
      "should call %s without a query string",
      async (_name, request, expectedPath) => {
        mockJsonResponse({});

        await request();

        const [url, requestInit] = mockFetch.mock.calls[0] as [
          string,
          RequestInit,
        ];
        expect(url).toContain(expectedPath);
        expect(url).not.toContain("?");
        expect(requestInit.method).toMatch(/GET|POST/);
      },
    );
  });

  describe("Token Refresh Flow", () => {
    it("should refresh token on 401 and retry request", async () => {
      api.setTokens("old-token", "valid-refresh-token");

      // First call returns 401
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status: 401,
        json: async () => ({ error: "Token expired" }),
      });

      // Refresh token call
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ access_token: "new-token" }),
      });

      // Retry of original request
      mockFetch.mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ id: "user-123" }),
      });

      const result = await api.getCurrentUser();

      expect(result.id).toBe("user-123");
      expect(mockFetch).toHaveBeenCalledTimes(3);
    });

    it("should throw error if refresh fails", async () => {
      api.setTokens("old-token", "invalid-refresh-token");

      // First call returns 401
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status: 401,
        json: async () => ({ error: "Token expired" }),
      });

      // Refresh token call fails
      mockFetch.mockResolvedValueOnce({
        ok: false,
        status: 401,
        json: async () => ({ error: "Invalid refresh token" }),
      });

      await expect(api.getCurrentUser()).rejects.toThrow("Session expired");
      expect(api.isAuthenticated).toBe(false);
    });
  });
});
