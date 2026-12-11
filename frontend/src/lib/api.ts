import { browser } from "$app/env";
import { PUBLIC_API_URL } from "$app/env/public";
import Decimal from "decimal.js";
import { authStore } from "./stores/auth";
import { HttpError, StreamError } from "./errors";
import { saveBlob } from "./utils/saveBlob";

/**
 * Get the API base URL.
 *
 * IMPORTANT: This must be a function (lazy evaluation) instead of a constant.
 *
 * Root Cause:
 * -----------
 * $app/env/public reads environment variables at runtime on the server,
 * then injects them into the client during SSR hydration. If we read the value
 * at module initialization time (const API_BASE = PUBLIC_API_URL), the client
 * may not have the values yet (before hydration completes), resulting in undefined
 * and falling back to localhost:8080.
 *
 * Solution:
 * ---------
 * Use a function that reads the env value when actually needed (at request time),
 * not at module initialization time. This ensures the value is read after hydration.
 *
 * @returns The API base URL from PUBLIC_API_URL env var, or localhost:8080 as fallback
 */
export function getApiBase(): string {
  let url = PUBLIC_API_URL || "http://localhost:8080";

  // Ensure URL has a protocol - if missing, add https://
  // This prevents URLs like "example.com/api" being treated as relative paths
  if (url && !url.startsWith("http://") && !url.startsWith("https://")) {
    url = `https://${url}`;
  }

  return url;
}

/**
 * Build a query string from a filter object.
 * Handles undefined/null values by skipping them, and converts
 * boolean values to 'true' string.
 *
 * @param filter - Object with filter parameters
 * @returns Query string with leading '?' or empty string if no params
 */
export function buildQuery(filter?: object): string {
  if (!filter) return "";

  const params = new URLSearchParams();

  for (const [key, value] of Object.entries(filter)) {
    if (value === undefined || value === null || value === "") {
      continue;
    }
    if (typeof value === "boolean") {
      params.set(key, "true");
    } else {
      params.set(key, String(value));
    }
  }

  const queryString = params.toString();
  return queryString ? `?${queryString}` : "";
}

function getCurrentTenantContext(): string | null {
  if (!browser || typeof window === "undefined") {
    return null;
  }

  try {
    return (
      new URL(window.location.href).searchParams.get("tenant")?.trim() || null
    );
  } catch {
    return null;
  }
}

interface TokenResponse {
  access_token: string;
  refresh_token: string;
  token_type: string;
  expires_in: number;
  user: {
    id: string;
    email: string;
    name: string;
  };
}

interface ApiError {
  error: string;
}

export interface RetryConfig {
  maxRetries: number;
  baseDelayMs: number;
  maxDelayMs: number;
}

export const DEFAULT_RETRY_CONFIG: RetryConfig = {
  maxRetries: 3,
  baseDelayMs: 1000,
  maxDelayMs: 10000,
};

const NO_RETRY: RetryConfig = { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 };

/**
 * Minimal retry config for testing - fast retries with minimal delay
 */
export const TEST_RETRY_CONFIG: RetryConfig = {
  maxRetries: 3,
  baseDelayMs: 10,
  maxDelayMs: 50,
};

/**
 * Check if an error is retryable (network errors or server errors)
 */
export function isRetryableError(error: unknown, status?: number): boolean {
  // Network errors (fetch failed)
  if (error instanceof TypeError && error.message.includes("fetch")) {
    return true;
  }

  // Server errors (5xx) are retryable
  if (status && status >= 500 && status <= 599) {
    return true;
  }

  // Rate limiting (429) is retryable
  if (status === 429) {
    return true;
  }

  return false;
}

/**
 * Calculate delay with exponential backoff and jitter
 */
export function calculateBackoffDelay(
  attempt: number,
  config: RetryConfig,
): number {
  // Exponential backoff: base * 2^attempt
  const exponentialDelay = config.baseDelayMs * Math.pow(2, attempt);

  // Add jitter (0-25% of delay) to prevent thundering herd
  const jitter = exponentialDelay * 0.25 * Math.random();

  // Cap at max delay
  return Math.min(exponentialDelay + jitter, config.maxDelayMs);
}

/**
 * Sleep for specified milliseconds
 */
function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** One server-sent event frame. */
export interface EventStreamFrame {
  event: string;
  id: string;
  data: string;
}

/**
 * Read a text/event-stream body and call onFrame for each frame that carries
 * data. Comment lines and frames without data are skipped; a final frame
 * without a trailing blank line is still delivered.
 */
export async function readEventStream(
  body: ReadableStream<Uint8Array>,
  onFrame: (frame: EventStreamFrame) => void | Promise<void>,
): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";

  const emit = async (raw: string) => {
    const frame: EventStreamFrame = { event: "", id: "", data: "" };
    const dataLines: string[] = [];
    for (const line of raw.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      if (line.startsWith("event:")) {
        frame.event = line.slice("event:".length).trim();
      } else if (line.startsWith("id:")) {
        frame.id = line.slice("id:".length).trim();
      } else if (line.startsWith("data:")) {
        dataLines.push(line.slice("data:".length).trimStart());
      }
    }
    if (dataLines.length === 0) return;
    frame.data = dataLines.join("\n");
    await onFrame(frame);
  };

  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, "\n");
      let end = buffer.indexOf("\n\n");
      while (end >= 0) {
        const raw = buffer.slice(0, end);
        buffer = buffer.slice(end + 2);
        await emit(raw);
        end = buffer.indexOf("\n\n");
      }
    }
    buffer += decoder.decode().replace(/\r\n/g, "\n");
    if (buffer.trim()) await emit(buffer);
  } finally {
    // Stops the download when onFrame throws or the caller gives up.
    reader.cancel().catch(() => {});
  }
}

class ApiClient {
  /**
   * Get the current access token from the auth store
   */
  private get accessToken(): string | null {
    return authStore.getAccessToken();
  }

  /**
   * Get the current refresh token from the auth store
   */
  private get refreshToken(): string | null {
    return authStore.getRefreshToken();
  }

  /**
   * Set tokens after login - use the auth store
   * @param access Access token
   * @param refresh Refresh token
   * @param rememberMe Whether to persist tokens across browser sessions
   */
  setTokens(access: string, refresh: string, rememberMe: boolean = false) {
    authStore.setTokens(access, refresh, rememberMe);
  }

  /**
   * Clear tokens on logout - use the auth store
   */
  clearTokens() {
    authStore.clearTokens();
  }

  /**
   * Check if user is authenticated
   */
  get isAuthenticated(): boolean {
    return !!this.accessToken;
  }

  private async request<T>(
    method: string,
    path: string,
    body?: unknown,
    skipAuth = false,
    retryConfig: RetryConfig = DEFAULT_RETRY_CONFIG,
    idempotencyKey?: string,
    canRefresh = true,
    credentials?: RequestCredentials,
  ): Promise<T> {
    const headers: Record<string, string> = {};
    if (idempotencyKey) headers["Idempotency-Key"] = idempotencyKey;

    if (!skipAuth && this.accessToken) {
      headers["Authorization"] = `Bearer ${this.accessToken}`;
    }
    if (!skipAuth && path.startsWith("/api/v1/admin/")) {
      const tenantContext = getCurrentTenantContext();
      if (tenantContext) {
        headers["X-Tenant-ID"] = tenantContext;
      }
    }

    const isFormData =
      typeof FormData !== "undefined" && body instanceof FormData;
    const requestBody = body
      ? isFormData
        ? body
        : JSON.stringify(body)
      : undefined;
    if (body !== undefined && !isFormData) {
      headers["Content-Type"] = "application/json";
    }

    let lastError: Error | null = null;
    let lastStatus: number | undefined;

    for (let attempt = 0; attempt <= retryConfig.maxRetries; attempt++) {
      try {
        const response = await fetch(`${getApiBase()}${path}`, {
          method,
          headers,
          body: requestBody,
          ...(credentials ? { credentials } : {}),
        });

        lastStatus = response.status;

        // Handle token refresh on 401
        if (response.status === 401 && !skipAuth) {
          if (canRefresh && this.refreshToken) {
            const refreshed = await this.refreshAccessToken();
            if (refreshed) {
              return this.request(method, path, body, false, retryConfig, idempotencyKey, false, credentials);
            }
          }
          // Refresh failed or no refresh token - clear tokens and redirect to login
          this.clearTokens();
          if (browser) {
            window.location.href = "/login";
          }
          throw new HttpError("Session expired. Please log in again.", 401);
        }

        // Check if we should retry server errors
        if (
          isRetryableError(null, response.status) &&
          attempt < retryConfig.maxRetries
        ) {
          const delay = calculateBackoffDelay(attempt, retryConfig);
          await sleep(delay);
          continue;
        }

        // Process response
        return await this.processResponse<T>(response);
      } catch (error) {
        lastError = error instanceof Error ? error : new Error(String(error));

        // Only retry on retryable errors
        if (
          isRetryableError(error, lastStatus) &&
          attempt < retryConfig.maxRetries
        ) {
          const delay = calculateBackoffDelay(attempt, retryConfig);
          await sleep(delay);
          continue;
        }

        throw lastError;
      }
    }

    // Should not reach here, but handle just in case
    throw lastError || new Error("Request failed after retries");
  }

  /**
   * Process the response and extract data
   */
  private async processResponse<T>(response: Response): Promise<T> {
    let data: unknown;
    try {
      data = await response.json();
    } catch {
      // Server returned non-JSON response (HTML error page, empty body, etc.)
      if (!response.ok) {
        throw new HttpError(
          `Request failed with status ${response.status}`,
          response.status,
        );
      }
      // For successful responses with no/invalid JSON, return empty object
      data = {};
    }

    if (!response.ok) {
      throw new HttpError(
        (data as ApiError).error ||
          `Request failed with status ${response.status}`,
        response.status,
      );
    }

    return this.parseDecimals(data) as T;
  }

  async fetchModuleFile(path: string): Promise<Blob> {
    const response = await this.fetchWithAuth(path, { method: "GET", headers: {} });
    if (!response.ok) {
      const error = await response.json().catch(() => ({} as ApiError));
      throw new HttpError(error.error || "Failed to download file", response.status);
    }
    return response.blob();
  }

  private parseDecimals(obj: unknown, key?: string): unknown {
    if (
      typeof obj === "string" &&
      /^-?\d+(\.\d+)?$/.test(obj) &&
      this.shouldParseDecimalField(key)
    ) {
      return new Decimal(obj);
    }
    if (Array.isArray(obj)) {
      return obj.map((item) => this.parseDecimals(item));
    }
    if (obj !== null && typeof obj === "object") {
      const result: Record<string, unknown> = {};
      for (const [key, value] of Object.entries(obj)) {
        result[key] = this.parseDecimals(value, key);
      }
      return result;
    }
    return obj;
  }

  private shouldParseDecimalField(key?: string): boolean {
    if (!key) return false;

    const normalized = key.toLowerCase();
    const stringFieldHints = [
      "id",
      "code",
      "number",
      "email",
      "phone",
      "postal",
      "country",
      "reg",
      "reference",
      "status",
      "type",
      "name",
      "date",
      "time",
      "currency",
      "token",
      "url",
      "slug",
      "iban",
      "bic",
      "swift",
      "file",
      "message",
      "description",
    ];
    if (
      stringFieldHints.some(
        (hint) =>
          normalized === hint ||
          normalized.endsWith(`_${hint}`) ||
          normalized.includes(`${hint}_`),
      )
    ) {
      return false;
    }

    const exactDecimalFields = [
      "general_ledger_balance",
      "difference",
    ];
    if (exactDecimalFields.includes(normalized)) {
      return true;
    }

    return [
      "amount",
      "balance",
      "total",
      "subtotal",
      "price",
      "rate",
      "percent",
      "percentage",
      "quantity",
      "debit",
      "credit",
      "vat",
      "tax",
      "discount",
      "income",
      "revenue",
      "expense",
      "payable",
      "receivable",
      "cost",
      "budget",
      "salary",
      "days",
      "hours",
      "net",
      "base",
      "current",
      "opening",
      "paid",
      "used",
      "limit",
    ].some((hint) => normalized.includes(hint));
  }

  private async refreshAccessToken(): Promise<boolean> {
    try {
      const data = await this.request<{ access_token: string }>(
        "POST",
        "/api/v1/auth/refresh",
        { refresh_token: this.refreshToken },
        true,
      );
      authStore.updateAccessToken(data.access_token);
      return true;
    } catch {
      this.clearTokens();
      return false;
    }
  }

  // Auth endpoints
  async register(email: string, password: string, name: string, firmName?: string) {
    const body: Record<string, string> = { email, password, name };
    if (firmName !== undefined) body.firm_name = firmName;
    return this.request<{ id: string; email: string; name: string; tenant?: { id: string; slug: string; onboarding_completed: boolean } }>(
      "POST",
      "/api/v1/auth/register",
      body,
      true,
    );
  }

  async registrationStatus() {
    return this.request<{ open: boolean; first_user: boolean }>(
      "GET",
      "/api/v1/auth/registration",
      undefined,
      true,
    );
  }

  async login(
    email: string,
    password: string,
    rememberMe: boolean = false,
    tenantId?: string,
  ): Promise<TokenResponse> {
    const data = await this.request<TokenResponse>(
      "POST",
      "/api/v1/auth/login",
      { email, password, tenant_id: tenantId },
      true,
    );
    this.setTokens(data.access_token, data.refresh_token, rememberMe);
    if (browser) sessionStorage.setItem("oa.paymentUser", data.user.id);
    return data;
  }

  // Passkey ceremonies are single-use, so none of these calls is retried.
  async beginPasskeyLogin() {
    return this.request<PasskeyBegin>("POST", "/api/v1/auth/passkeys/login/begin", {}, true, NO_RETRY);
  }

  async finishPasskeyLogin(
    ceremony: string,
    credential: unknown,
    rememberMe: boolean = false,
    tenantId?: string,
  ): Promise<TokenResponse> {
    const data = await this.request<TokenResponse>(
      "POST",
      "/api/v1/auth/passkeys/login/finish",
      { ceremony, credential, tenant_id: tenantId },
      true,
      NO_RETRY,
    );
    this.setTokens(data.access_token, data.refresh_token, rememberMe);
    if (browser) sessionStorage.setItem("oa.paymentUser", data.user.id);
    return data;
  }

  async listPasskeys() {
    return this.request<Passkey[]>("GET", "/api/v1/me/passkeys");
  }

  async beginPasskeyRegistration(password: string) {
    return this.request<PasskeyBegin>("POST", "/api/v1/me/passkeys/register/begin", { password }, false, NO_RETRY);
  }

  async finishPasskeyRegistration(ceremony: string, credential: unknown, label: string) {
    return this.request<Passkey>(
      "POST",
      "/api/v1/me/passkeys/register/finish",
      { ceremony, credential, label },
      false,
      NO_RETRY,
    );
  }

  async deletePasskey(id: string, password: string) {
    return this.request<void>("DELETE", `/api/v1/me/passkeys/${encodeURIComponent(id)}`, { password }, false, NO_RETRY);
  }

  async revokeAllSessions() {
    return this.request<{ status: string }>("DELETE", "/api/v1/auth/sessions");
  }

  logout() {
    this.clearTokens();
  }

  // User endpoints
  async getCurrentUser() {
    return this.request<CurrentUser>("GET", "/api/v1/me");
  }

  /** Updates the signed-in user's own profile. Omitted fields stay unchanged. */
  async updateCurrentUser(data: Partial<Pick<CurrentUser, "name" | "phone" | "jurisdiction" | "license_type" | "license_number">>) {
    return this.request<CurrentUser>("PUT", "/api/v1/me", data);
  }

  async getMyTenants() {
    return this.request<TenantMembership[]>("GET", "/api/v1/me/tenants");
  }

  // Tenant endpoints
  async createTenant(name: string, slug: string, settings?: TenantSettings, vertical?: string) {
    return this.request<Tenant>("POST", "/api/v1/tenants", {
      name,
      slug,
      settings,
      ...(vertical ? { vertical } : {}),
    });
  }

  async listModules(tenantId: string) {
    return this.request<Array<{ id: string; navigation: {label: string; path: string}[] | null; managed: boolean; unlock: boolean; activate?: boolean; access: { enabled: boolean; read: boolean; write: boolean } }>>(
      "GET", `/api/v1/tenants/${tenantId}/modules`);
  }

  /** Emails a 6-digit unlock code to the address for the assistant module. */
  async startAssistantUnlock(tenantId: string, email: string) {
    return this.request<{ status: string }>("POST", `/api/v1/tenants/${tenantId}/modules/assistant/unlock/start`, { email });
  }

  /** Exchanges the emailed code for the assistant receipt and enables it. */
  async confirmAssistantUnlock(tenantId: string, email: string, code: string) {
    return this.request<void>("POST", `/api/v1/tenants/${tenantId}/modules/assistant/unlock/confirm`, { email, code });
  }

  /** Redeems a paid activation code for the module and enables it. The code is sent as typed. */
  async activateModule(tenantId: string, moduleId: string, code: string) {
    return this.request<void>("POST", `/api/v1/tenants/${tenantId}/modules/${moduleId}/activate`, { code });
  }

  async setModuleEnabled(tenantId: string, moduleId: string, enabled: boolean) {
    return this.request<void>("PUT", `/api/v1/tenants/${tenantId}/modules/${moduleId}`, { enabled });
  }

  async getTenant(tenantId: string) {
    return this.request<Tenant>("GET", `/api/v1/tenants/${tenantId}`);
  }

  async updateTenant(
    tenantId: string,
    data: { name?: string; settings?: Partial<TenantSettings>; vertical?: string | null },
  ) {
    return this.request<Tenant>("PUT", `/api/v1/tenants/${tenantId}`, data);
  }

  async setChatRetention(tenantId: string, days: number) {
    return this.request<Tenant>('PUT', `/api/v1/tenants/${tenantId}`, { chat_retention_days: days });
  }

  async setFinanceAssistantProvider(tenantId: string, enabled: boolean) {
    return this.request<Tenant>('PUT', `/api/v1/tenants/${tenantId}`, { finance_assistant_provider: enabled });
  }

  async setAIEnabled(tenantId: string, enabled: boolean) {
    return this.request<Tenant>('PUT', `/api/v1/tenants/${tenantId}`, { ai_enabled: enabled });
  }

  async setChatAgent(tenantId: string, agentId: string, enabled: boolean) {
    return this.request<Tenant>("PUT", `/api/v1/tenants/${tenantId}`, {
      chat_agent: { id: agentId, enabled },
    });
  }

  async completeOnboarding(tenantId: string) {
    return this.request<{ success: boolean }>(
      "POST",
      `/api/v1/tenants/${tenantId}/complete-onboarding`,
    );
  }

  async listTenantAuditEvents(tenantId: string, limit: number = 50) {
    return this.request<TenantAuditEvent[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/audit-events?limit=${limit}`,
    );
  }

  async listAgentMembers(tenantId: string) {
    return this.request<AgentMemberRoster>("GET", `/api/v1/tenants/${tenantId}/agent-members`);
  }

  async createAgentMember(tenantId: string, name: string) {
    return this.request<AgentMember>("POST", `/api/v1/tenants/${tenantId}/agent-members`, { name }, false, NO_RETRY);
  }

  async renameAgentMember(tenantId: string, id: string, name: string) {
    return this.request("PATCH", `/api/v1/tenants/${tenantId}/agent-members/${id}`, { name });
  }

  async revokeAgentMember(tenantId: string, id: string) {
    return this.request("DELETE", `/api/v1/tenants/${tenantId}/agent-members/${id}`);
  }

  async listRunnerCredentials(tenantId: string, agentId: string) {
    return this.request<RunnerCredential[]>("GET", `/api/v1/tenants/${tenantId}/agent-members/${agentId}/runner-credentials`);
  }

  async issueRunnerCredential(tenantId: string, agentId: string) {
    return this.request<RunnerCredential & { token: string }>("POST", `/api/v1/tenants/${tenantId}/agent-members/${agentId}/runner-credentials`, {}, false, NO_RETRY);
  }

  async revokeRunnerCredential(tenantId: string, agentId: string, id: string) {
    return this.request("DELETE", `/api/v1/tenants/${tenantId}/agent-members/${agentId}/runner-credentials/${id}`, undefined, false, NO_RETRY);
  }

  async listAgentRuns(tenantId: string, agentId: string) {
    return this.request<AgentRun[]>("GET", `/api/v1/tenants/${tenantId}/agent-members/${agentId}/runs`);
  }

  async setAgentMembersPaused(tenantId: string, paused: boolean) {
    return this.request("PUT", `/api/v1/tenants/${tenantId}/agent-members/pause`, { paused });
  }

  async listTenantUsers(tenantId: string) {
    return this.request<TenantUser[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/users`,
    );
  }

  async updateTenantUserRole(
    tenantId: string,
    userId: string,
    role: EditableTenantRole,
  ) {
    return this.request<{ status: string }>(
      "PUT",
      `/api/v1/tenants/${tenantId}/users/${userId}/role`,
      { role },
    );
  }

  async updateTenantUserStatus(
    tenantId: string,
    userId: string,
    isActive: boolean,
  ) {
    return this.request<{ status: string; is_active: boolean }>(
      "PUT",
      `/api/v1/tenants/${tenantId}/users/${userId}/status`,
      { is_active: isActive },
    );
  }

  async removeTenantUser(tenantId: string, userId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/users/${userId}`,
    );
  }

  async listTenantUserAuthSessions(
    tenantId: string,
    userId: string,
    includeInactive = false,
  ) {
    const query = buildQuery({ include_inactive: includeInactive });
    return this.request<RefreshSession[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/users/${userId}/sessions${query}`,
    );
  }

  async revokeTenantUserAuthSession(
    tenantId: string,
    userId: string,
    sessionId: string,
  ) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/users/${userId}/sessions/${sessionId}`,
    );
  }

  async revokeTenantUserAuthSessions(tenantId: string, userId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/users/${userId}/sessions`,
    );
  }

  async listAPITokens(tenantId: string) {
    return this.request<APIToken[]>("GET", `/api/v1/tenants/${tenantId}/api-tokens`);
  }

  /** Creates a personal token. Not retried: a retry could mint a token whose secret is never shown. */
  async createAPIToken(tenantId: string, data: { name: string; expires_at?: string }) {
    return this.request<CreateAPITokenResult>(
      "POST",
      `/api/v1/tenants/${tenantId}/api-tokens`,
      data,
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async revokeAPIToken(tenantId: string, tokenId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/api-tokens/${tokenId}`,
    );
  }

  /** Provider keys (ADR-007). Owners/admins only; secret values are never returned. */
  async listProviderKeys(tenantId: string) {
    return this.request<ProviderKeyStatus[]>("GET", `/api/v1/tenants/${tenantId}/credentials`);
  }

  async saveProviderKeys(tenantId: string, provider: string, values: Record<string, string>) {
    return this.request<{ status: string }>(
      "PUT",
      `/api/v1/tenants/${tenantId}/credentials/${encodeURIComponent(provider)}`,
      { values },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  /**
   * Starts the OpenRouter sign-in. Call it only after the admin has agreed to data sharing with
   * OpenRouter; the API records that agreement when the key is saved. The API sets a short-lived
   * HttpOnly cookie holding the PKCE verifier, so this call and the completion must send cookies.
   */
  async startOpenRouterConnect(tenantId: string) {
    return this.request<{ authorization_url: string }>(
      "POST",
      `/api/v1/tenants/${tenantId}/credentials/openrouter/connect/start`,
      { acknowledge_data_sharing: true },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
      undefined,
      true,
      "include",
    );
  }

  /** Exchanges the OpenRouter callback code for a key saved as the `ai.openrouter` entry. */
  async completeOpenRouterConnect(tenantId: string, code: string) {
    return this.request<ProviderKeyStatus>(
      "POST",
      `/api/v1/tenants/${tenantId}/credentials/openrouter/connect/complete`,
      { code },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
      undefined,
      true,
      "include",
    );
  }

  /** Agent model assignments (#342). Owners/admins only; the provider must be configured and acknowledged. */
  async listAgentModels(tenantId: string) {
    return this.request<AgentModelAssignment[]>("GET", `/api/v1/tenants/${tenantId}/agent-models`);
  }

  async setAgentModel(tenantId: string, agentId: string, provider: string, model: string) {
    return this.request<AgentModelAssignment>(
      "PUT",
      `/api/v1/tenants/${tenantId}/agent-models/${encodeURIComponent(agentId)}`,
      { provider, model },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async removeAgentModel(tenantId: string, agentId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/agent-models/${encodeURIComponent(agentId)}`,
    );
  }

  /** Lists the models a stored provider returns for this workspace's key. */
  async testProvider(tenantId: string, provider: string) {
    return this.request<{ ok: boolean; models: string[] }>(
      "POST",
      `/api/v1/tenants/${tenantId}/credentials/${encodeURIComponent(provider)}/test`,
      {},
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async removeProviderKeys(tenantId: string, provider: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/credentials/${encodeURIComponent(provider)}`,
    );
  }

  async acknowledgeProvider(tenantId: string, provider: string) {
    return this.request<{ status: string }>(
      "PUT",
      `/api/v1/tenants/${tenantId}/credentials/${encodeURIComponent(provider)}/acknowledgement`,
    );
  }

  async withdrawProviderAcknowledgement(tenantId: string, provider: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/credentials/${encodeURIComponent(provider)}/acknowledgement`,
    );
  }

  async listTenantUserAPITokens(tenantId: string, userId: string) {
    return this.request<APIToken[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/users/${userId}/api-tokens`,
    );
  }

  async revokeTenantUserAPIToken(
    tenantId: string,
    userId: string,
    tokenId: string,
  ) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/users/${userId}/api-tokens/${tokenId}`,
    );
  }

  async listTenantUserSecurityAuditEvents(
    tenantId: string,
    userId: string,
    limit: number = 50,
  ) {
    const query = buildQuery({ limit });
    return this.request<SecurityAuditEvent[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/users/${userId}/security-events${query}`,
    );
  }

  async listInvitations(tenantId: string) {
    return this.request<UserInvitation[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/invitations`,
    );
  }

  async createInvitation(tenantId: string, data: CreateInvitationRequest) {
    return this.request<CreatedInvitation>(
      "POST",
      `/api/v1/tenants/${tenantId}/invitations`,
      data,
    );
  }

  async getInvitation(token: string) {
    return this.request<UserInvitation>(
      "GET",
      `/api/v1/invitations/${encodeURIComponent(token)}`,
      undefined,
      true,
    );
  }

  async acceptInvitation(data: AcceptInvitationRequest) {
    return this.request<TenantMembership>(
      "POST",
      "/api/v1/invitations/accept",
      data,
      true,
    );
  }

  async revokeInvitation(tenantId: string, invitationId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/invitations/${invitationId}`,
    );
  }

  /**
   * Send one AI chat turn and stream the reply. `onDelta` receives reply text
   * as it arrives; the returned reply is the final, authoritative one. Abort
   * `signal` to cancel: the server then cancels the model request.
   * Non-2xx responses throw HttpError; a failure reported mid-stream throws
   * StreamError with a message that is safe to show.
   */
  async streamAIChat(
    tenantId: string,
    data: AIChatRequest,
    options: { onDelta: (text: string) => void; signal?: AbortSignal },
  ): Promise<AIChatReply> {
    return this.streamChat(`/api/v1/tenants/${tenantId}/ai/chat`, data, options);
  }

  /** Streams a turn from the assistant module's chat endpoint. */
  async streamAssistantChat(
    tenantId: string,
    data: AIChatRequest,
    options: { onDelta: (text: string) => void; signal?: AbortSignal },
  ): Promise<AIChatReply> {
    return this.streamChat(`/api/v1/tenants/${tenantId}/modules/assistant/chat`, data, options);
  }

  /** Assistant module conversation history. */
  async listAssistantConversations(tenantId: string) {
    return this.request<AssistantConversation[]>(
      "GET", `/api/v1/tenants/${tenantId}/modules/assistant/conversations`);
  }

  async getAssistantConversation(tenantId: string, id: string) {
    return this.request<AssistantMessage[]>(
      "GET", `/api/v1/tenants/${tenantId}/modules/assistant/conversations/${id}`);
  }

  async deleteAssistantConversation(tenantId: string, id: string) {
    return this.request<void>(
      "DELETE", `/api/v1/tenants/${tenantId}/modules/assistant/conversations/${id}`);
  }

  private async streamChat(
    path: string,
    data: AIChatRequest,
    options: { onDelta: (text: string) => void; signal?: AbortSignal },
  ): Promise<AIChatReply> {
    const response = await this.fetchWithAuth(
      path,
      {
        method: "POST",
        headers: {
          Accept: "text/event-stream",
          "Content-Type": "application/json",
        },
        body: JSON.stringify(data),
        signal: options.signal,
      },
    );

    // Errors, and servers that answer without streaming, send plain JSON.
    if (
      !response.ok ||
      response.headers?.get("Content-Type")?.includes("application/json")
    ) {
      const reply = await this.processResponse<AIChatReply>(response);
      if (reply.text) options.onDelta(reply.text);
      return reply;
    }
    if (!response.body) {
      throw new StreamError("The reply could not be read.");
    }

    let reply: AIChatReply | null = null;
    await readEventStream(response.body, (frame) => {
      const payload = JSON.parse(frame.data);
      if (frame.event === "delta") {
        if (payload.text) options.onDelta(payload.text);
      } else if (frame.event === "done") {
        reply = this.parseDecimals(payload) as AIChatReply;
      } else if (frame.event === "error") {
        throw new StreamError(payload.message || "The assistant could not answer.");
      }
    });
    if (!reply) {
      throw new StreamError("The reply ended before it was complete.");
    }
    return reply;
  }

  /**
   * fetch with the bearer token, refreshing it once on 401. A request that
   * is still unauthorized clears the session and redirects to login.
   */
  private async fetchWithAuth(
    path: string,
    init: RequestInit & { headers: Record<string, string> },
  ): Promise<Response> {
    const headers = { ...init.headers };
    const send = () => {
      if (this.accessToken) {
        headers["Authorization"] = `Bearer ${this.accessToken}`;
      }
      return fetch(`${getApiBase()}${path}`, { ...init, headers });
    };

    let response = await send();
    if (response.status === 401) {
      if (this.refreshToken && (await this.refreshAccessToken())) {
        response = await send();
      }
      if (response.status === 401) {
        this.clearTokens();
        if (browser) {
          window.location.href = "/login";
        }
        throw new HttpError("Session expired. Please log in again.", 401);
      }
    }
    return response;
  }

  async listFiles(tenantId: string, scope?: FileScope) {
    const query = buildQuery(scope ? { scope: scope.type, scope_id: scope.id } : {});
    return this.request<WorkspaceFile[]>("GET", `/api/v1/tenants/${tenantId}/files${query}`);
  }

  async uploadFile(tenantId: string, scope: FileScope, file: File) {
    const form = new FormData();
    form.set("scope", scope.type);
    form.set("scope_id", scope.id);
    form.set("file", file);
    return this.request<WorkspaceFile>("POST", `/api/v1/tenants/${tenantId}/files`, form, false, NO_RETRY);
  }

  async shareFile(tenantId: string, fileId: string, scope: FileScope) {
    return this.request<WorkspaceFile>("POST", `/api/v1/tenants/${tenantId}/files/${fileId}/shares`,
      { scope: scope.type, scope_id: scope.id, confirmed: true }, false, NO_RETRY);
  }

  async removeFileShare(tenantId: string, fileId: string, scope: FileScope) {
    return this.request<void>("DELETE", `/api/v1/tenants/${tenantId}/files/${fileId}/shares/${scope.type}/${scope.id}`,
      undefined, false, NO_RETRY);
  }

  async downloadWorkspaceFile(tenantId: string, file: WorkspaceFile) {
    saveBlob(await this.fetchModuleFile(`/api/v1/tenants/${tenantId}/files/${file.id}/download`), file.file_name);
  }

  // Contact endpoints
  async listContacts(tenantId: string, filter?: ContactFilter) {
    const query = buildQuery(filter);
    return this.request<Contact[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/contacts${query}`,
    );
  }

  async createContact(tenantId: string, data: CreateContactRequest) {
    // A lost response can follow a committed contact; a replay would duplicate it.
    const contact = await this.request<Contact>(
      "POST",
      `/api/v1/tenants/${tenantId}/contacts`,
      data,
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
    if (!contact?.id) throw new Error("Contact creation returned no contact ID");
    return contact;
  }

  async importContacts(tenantId: string, data: ImportContactsRequest) {
    return this.request<ImportContactsResult>(
      "POST",
      `/api/v1/tenants/${tenantId}/contacts/import`,
      data,
    );
  }

  async getContact(tenantId: string, contactId: string) {
    return this.request<Contact>(
      "GET",
      `/api/v1/tenants/${tenantId}/contacts/${contactId}`,
    );
  }

  async updateContact(
    tenantId: string,
    contactId: string,
    data: UpdateContactRequest,
  ) {
    return this.request<Contact>(
      "PUT",
      `/api/v1/tenants/${tenantId}/contacts/${contactId}`,
      data,
    );
  }

  async deleteContact(tenantId: string, contactId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/contacts/${contactId}`,
    );
  }

  async listWorkspaceMatters(tenantId: string) {
    return this.request<MatterWorkspaceRow[]>("GET", `/api/v1/tenants/${tenantId}/matters`);
  }

  async setMatterMetadata(tenantId: string, matterId: string, metadata: MatterMetadata & { expected?: MatterMetadata }) {
    return this.request<void>("PUT", `/api/v1/tenants/${tenantId}/matters/${matterId}/metadata`, metadata);
  }

  async getMatterAccess(tenantId: string, matterId: string) {
    return this.request<{ restricted: boolean; user_ids: string[] }>("GET", `/api/v1/tenants/${tenantId}/matters/${matterId}/access`);
  }

  async listMatters(tenantId: string, contactId: string) {
    return this.request<Matter[]>("GET", `/api/v1/tenants/${tenantId}/contacts/${contactId}/matters`);
  }

  async createMatter(tenantId: string, contactId: string, name: string) {
    return this.request<Matter>("POST", `/api/v1/tenants/${tenantId}/contacts/${contactId}/matters`,
      { name }, false, { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 });
  }

  async search(tenantId: string, q: string) {
    return this.request<SearchResults>("GET", `/api/v1/tenants/${tenantId}/search?q=${encodeURIComponent(q)}`);
  }

  async getMatter(tenantId: string, matterId: string) {
    return this.request<MatterWorkspaceRow>("GET", `/api/v1/tenants/${tenantId}/matters/${matterId}`);
  }

  // Workflow board & task endpoints (#127 Stage 2)
  async listTaskBoards(tenantId: string) {
    return this.request<TaskBoard[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/task-boards`,
    );
  }

  async createTaskBoard(tenantId: string, name: string) {
    return this.request<TaskBoard>(
      "POST",
      `/api/v1/tenants/${tenantId}/task-boards`,
      { name },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async updateTaskBoard(tenantId: string, boardId: string, name: string) {
    return this.request<TaskBoard>(
      "PUT",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}`,
      { name },
    );
  }

  async listTaskColumns(tenantId: string, boardId: string) {
    return this.request<TaskColumn[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/columns`,
    );
  }

  async createTaskColumn(
    tenantId: string,
    boardId: string,
    data: SaveTaskColumnRequest,
  ) {
    return this.request<TaskColumn>(
      "POST",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/columns`,
      {
        name: data.name,
        position: data.position,
        completed: Boolean(data.completed),
        handoff: data.handoff,
      },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async updateTaskColumn(
    tenantId: string,
    boardId: string,
    columnId: string,
    data: SaveTaskColumnRequest,
  ) {
    return this.request<TaskColumn>(
      "PUT",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/columns/${columnId}`,
      {
        name: data.name,
        position: data.position,
        completed: Boolean(data.completed),
        handoff: data.handoff,
      },
    );
  }

  async deleteTaskColumn(tenantId: string, boardId: string, columnId: string) {
    return this.request<void>(
      "DELETE",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/columns/${columnId}`,
    );
  }

  async listTaskTemplates(tenantId: string, boardId: string) {
    return this.request<TaskTemplate[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/templates`,
    );
  }

  async createTaskTemplate(
    tenantId: string,
    boardId: string,
    data: SaveTaskTemplateRequest,
  ) {
    return this.request<TaskTemplate>(
      "POST",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/templates`,
      {
        name: data.name,
        items: data.items.map(({ column_id, title, description }) => ({
          column_id,
          title,
          description,
        })),
      },
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async updateTaskTemplate(
    tenantId: string,
    boardId: string,
    templateId: string,
    data: SaveTaskTemplateRequest,
  ) {
    return this.request<TaskTemplate>(
      "PUT",
      `/api/v1/tenants/${tenantId}/task-boards/${boardId}/templates/${templateId}`,
      {
        name: data.name,
        items: data.items.map(({ column_id, title, description }) => ({
          column_id,
          title,
          description,
        })),
      },
    );
  }

  /** Shipped starter boards (stages and task lists). Reviewed=false means show as a draft. */
  async listStarterTemplates(tenantId: string) {
    return this.request<StarterTemplate[]>("GET", `/api/v1/tenants/${tenantId}/starter-templates`);
  }

  /** Creates a starter's board, columns and task template from one shipped key. */
  async installStarterTemplate(tenantId: string, key: string) {
    return this.request<StarterInstall>(
      "POST",
      `/api/v1/tenants/${tenantId}/starter-templates/${encodeURIComponent(key)}/install`,
      undefined,
      false,
      NO_RETRY, // A repeat install conflicts (409), so never retry it blindly.
    );
  }

  /** Creates the firm's sample client and matter, optionally applying a task template. */
  async createSampleMatter(tenantId: string, templateId?: string) {
    return this.request<SampleMatter>(
      "POST",
      `/api/v1/tenants/${tenantId}/sample-matter`,
      templateId ? { template_id: templateId } : undefined,
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async applyTaskTemplate(
    tenantId: string,
    matterId: string,
    templateId: string,
  ) {
    return this.request<MatterTask[]>(
      "POST",
      `/api/v1/tenants/${tenantId}/matters/${matterId}/task-templates/${templateId}/apply`,
      undefined,
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async listTasks(tenantId: string, filter?: TaskListFilter) {
    const query = buildQuery(filter);
    return this.request<TaskPage>(
      "GET",
      `/api/v1/tenants/${tenantId}/tasks${query}`,
    );
  }

  async listMatterTasks(
    tenantId: string,
    matterId: string,
    filter?: TaskListFilter,
  ) {
    const query = buildQuery(filter);
    return this.request<TaskPage>(
      "GET",
      `/api/v1/tenants/${tenantId}/matters/${matterId}/tasks${query}`,
    );
  }

  async listDeadlines(
    tenantId: string,
    period: DeadlinePeriod,
    filter?: TaskListFilter,
  ) {
    const query = buildQuery({ ...filter, period });
    return this.request<TaskPage>(
      "GET",
      `/api/v1/tenants/${tenantId}/deadlines${query}`,
    );
  }

  async getTask(tenantId: string, taskId: string, matterId?: string) {
    const path = matterId
      ? `/api/v1/tenants/${tenantId}/matters/${matterId}/tasks/${taskId}`
      : `/api/v1/tenants/${tenantId}/tasks/${taskId}`;
    return this.request<MatterTask>("GET", path);
  }

  async createTask(
    tenantId: string,
    matterId: string,
    data: CreateTaskRequest,
  ) {
    return this.request<MatterTask>(
      "POST",
      `/api/v1/tenants/${tenantId}/matters/${matterId}/tasks`,
      data,
      false,
      { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 },
    );
  }

  async patchTask(
    tenantId: string,
    taskId: string,
    data: PatchTaskRequest,
    matterId?: string,
  ) {
    const payload: PatchTaskRequest = {};
    if (data.high_priority !== undefined) payload.high_priority = data.high_priority;
    if (data.whole_matter !== undefined) payload.whole_matter = data.whole_matter;
    if (data.title !== undefined) payload.title = data.title;
    if (data.description !== undefined) payload.description = data.description;
    if (data.column_id !== undefined) payload.column_id = data.column_id;
    if (data.assignee_user_id !== undefined) {
      payload.assignee_user_id = data.assignee_user_id;
    }
    if (data.due_date !== undefined) payload.due_date = data.due_date;

    const path = matterId
      ? `/api/v1/tenants/${tenantId}/matters/${matterId}/tasks/${taskId}`
      : `/api/v1/tenants/${tenantId}/tasks/${taskId}`;
    return this.request<MatterTask>("PATCH", path, payload);
  }

  async setTaskPin(tenantId: string, taskId: string, pinned: boolean) {
    return this.request<void | { pinned: boolean }>(pinned ? "PUT" : "DELETE", `/api/v1/tenants/${tenantId}/tasks/${taskId}/pin`);
  }

  async getTaskReview(tenantId: string, taskId: string) {
    return this.request<TaskReview>("GET", `/api/v1/tenants/${tenantId}/tasks/${taskId}/review`);
  }

  async submitTaskDraft(tenantId: string, taskId: string, data: SubmitDraftRequest) {
    return this.request<TaskReview>("POST", `/api/v1/tenants/${tenantId}/tasks/${taskId}/drafts`, data, false, { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 });
  }

  async decideTaskReview(tenantId: string, taskId: string, version: number, decision: ReviewDecision) {
    return this.request<TaskReview>("POST", `/api/v1/tenants/${tenantId}/tasks/${taskId}/review`, { version, decision }, false, { ...DEFAULT_RETRY_CONFIG, maxRetries: 0 });
  }

  async listMatterActivity(tenantId: string, matterId?: string, before?: number) {
    return this.request<MatterActivity[]>("GET", `/api/v1/tenants/${tenantId}/matter-activity${buildQuery({ matter_id: matterId, before })}`);
  }

  async getTaskHistory(tenantId: string, taskId: string) {
    return this.request<TaskEvent[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/tasks/${taskId}/history`,
    );
  }




































  // Email endpoints
  async getSMTPConfig(tenantId: string) {
    return this.request<SMTPConfig>(
      "GET",
      `/api/v1/tenants/${tenantId}/settings/smtp`,
    );
  }

  async updateSMTPConfig(tenantId: string, data: UpdateSMTPConfigRequest) {
    return this.request<{ status: string }>(
      "PUT",
      `/api/v1/tenants/${tenantId}/settings/smtp`,
      data,
    );
  }

  async testSMTP(tenantId: string, recipientEmail: string) {
    return this.request<TestSMTPResponse>(
      "POST",
      `/api/v1/tenants/${tenantId}/settings/smtp/test`,
      { recipient_email: recipientEmail },
    );
  }

  async getEmailLog(tenantId: string, limit = 50) {
    return this.request<EmailLog[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/email-log?limit=${limit}`,
    );
  }

  /** Self-hosted backup health. Owners and admins only; other installs report `not_configured`. */
  async getBackupStatus() {
    return this.request<BackupStatus>("GET", "/api/v1/admin/backup-status");
  }

  // Plugin Registries (Admin)
  async listPluginRegistries() {
    return this.request<PluginRegistry[]>(
      "GET",
      "/api/v1/admin/plugin-registries",
    );
  }

  async addPluginRegistry(name: string, url: string, description?: string) {
    return this.request<PluginRegistry>(
      "POST",
      "/api/v1/admin/plugin-registries",
      {
        name,
        url,
        description,
      },
    );
  }

  async removePluginRegistry(registryId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/admin/plugin-registries/${registryId}`,
    );
  }

  async syncPluginRegistry(registryId: string) {
    return this.request<{ status: string }>(
      "POST",
      `/api/v1/admin/plugin-registries/${registryId}/sync`,
    );
  }

  // Plugins (Admin - Instance Level)
  async listPlugins() {
    return this.request<Plugin[]>("GET", "/api/v1/admin/plugins");
  }

  async searchPlugins(query: string) {
    return this.request<PluginSearchResult[]>(
      "GET",
      `/api/v1/admin/plugins/search?q=${encodeURIComponent(query)}`,
    );
  }

  async getPluginPermissions() {
    return this.request<Record<string, PluginPermission>>(
      "GET",
      "/api/v1/admin/plugins/permissions",
    );
  }

  async installPlugin(repositoryUrl: string) {
    return this.request<Plugin>("POST", "/api/v1/admin/plugins/install", {
      repository_url: repositoryUrl,
    });
  }

  async getPlugin(pluginId: string) {
    return this.request<Plugin>("GET", `/api/v1/admin/plugins/${pluginId}`);
  }

  async uninstallPlugin(pluginId: string) {
    return this.request<{ status: string }>(
      "DELETE",
      `/api/v1/admin/plugins/${pluginId}`,
    );
  }

  async enablePlugin(pluginId: string, permissions: string[]) {
    return this.request<Plugin>(
      "POST",
      `/api/v1/admin/plugins/${pluginId}/enable`,
      {
        granted_permissions: permissions,
      },
    );
  }

  async disablePlugin(pluginId: string) {
    return this.request<Plugin>(
      "POST",
      `/api/v1/admin/plugins/${pluginId}/disable`,
    );
  }

  // Tenant Plugin Management
  async listTenantPlugins(tenantId: string) {
    return this.request<TenantPlugin[]>(
      "GET",
      `/api/v1/tenants/${tenantId}/plugins`,
    );
  }

  async enableTenantPlugin(
    tenantId: string,
    pluginId: string,
    settings?: Record<string, unknown>,
  ) {
    return this.request<TenantPlugin>(
      "POST",
      `/api/v1/tenants/${tenantId}/plugins/${pluginId}/enable`,
      settings ? { settings } : undefined,
    );
  }

  async disableTenantPlugin(tenantId: string, pluginId: string) {
    return this.request<{ status: string }>(
      "POST",
      `/api/v1/tenants/${tenantId}/plugins/${pluginId}/disable`,
    );
  }

  async getTenantPluginSettings(tenantId: string, pluginId: string) {
    return this.request<TenantPluginSettings>(
      "GET",
      `/api/v1/tenants/${tenantId}/plugins/${pluginId}/settings`,
    );
  }

  async updateTenantPluginSettings(
    tenantId: string,
    pluginId: string,
    settings: Record<string, unknown>,
  ) {
    return this.request<TenantPluginSettings>(
      "PUT",
      `/api/v1/tenants/${tenantId}/plugins/${pluginId}/settings`,
      { settings },
    );
  }

  // Generic POST for ad-hoc requests (e.g. AI chat)
  async post<T>(path: string, body: unknown): Promise<T> {
    return this.request<T>('POST', path, body);
  }

  /** Authenticated request to a module's API path. Module DTOs stay in the module, not here. */
  // Modules download authenticated files (e.g. PDFs) through this; a plain link would lack the token.
  async downloadModuleFile(path: string, fileName: string) {
    saveBlob(await this.fetchModuleFile(path), fileName);
  }

  async requestModule<T>(method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE', path: string, body?: unknown): Promise<T> {
    // Ledger writes are not idempotent; a retried POST after a lost response would duplicate them.
    return this.request<T>(method, path, body, false, method === 'GET' ? undefined : NO_RETRY);
  }
}

// Types
export interface Tenant {
  id: string;
  name: string;
  slug: string;
  schema_name: string;
  settings: TenantSettings;
  is_active: boolean;
  onboarding_completed: boolean;
  vertical?: string | null;
  chat_agents?: ChatAgent[];
  chat_retention_days?: number;
  ai_enabled?: boolean;
  finance_assistant_provider?: boolean;
  created_at: string;
  updated_at: string;
}

export interface TenantSettings {
  country_code: string;
  timezone: string;
  date_format: string;
  reg_code?: string;
  address?: string;
  email?: string;
  phone?: string;
  logo?: string;
  matter_label?: string;
  matter_label_plural?: string;
  firm_type?: string;
  province?: string;
  firm_size?: string;
  practice_areas?: PracticeArea[];
  primary_practice_area?: string;
  clients_served?: string[];
  practice_description?: string;
}

export interface StarterTemplate {
  key: string;
  name: string;
  description: string;
  version: number;
  reviewed: boolean;
  /** Practice area codes this starter suits, e.g. "10". */
  practice_areas: string[];
  stages: string[];
  tasks: { stage: string; title: string }[];
}

export interface StarterInstall {
  board: { id: string; name: string };
  columns: unknown[];
  template: { id: string; name: string };
}

export interface CurrentUser {
  id: string;
  email: string;
  name: string;
  is_instance_operator?: boolean;
  phone?: string;
  jurisdiction?: string;
  /** "none", "lawyer" or "paralegal"; empty when never set. */
  license_type?: string;
  license_number?: string;
  created_at: string;
}

export interface PracticeArea {
  code: string;
  name: string;
}

export type TenantAuditAction =
  | "user_role_updated"
  | "user_removed"
  | "invitation_created"
  | "invitation_revoked"
  | "tenant_updated"
  | "user_session_revoked"
  | "user_sessions_revoked"
  | "user_api_token_revoked"
  | "user_status_updated"
  | "provider_keys_updated"
  | "provider_keys_removed"
  | "provider_acknowledged"
  | "provider_acknowledgement_withdrawn";

export type TenantAuditTargetType = "user" | "invitation" | "tenant" | "provider";

export interface TenantAuditEvent {
  id: string;
  tenant_id: string;
  actor_user_id?: string;
  action: TenantAuditAction;
  target_type: TenantAuditTargetType;
  target_id: string;
  target_email?: string;
  metadata?: Record<string, string>;
  created_at: string;
}

export type TenantRole = "owner" | "admin" | "accountant" | "viewer";

export type EditableTenantRole = Exclude<TenantRole, "owner">;

export interface AgentMember {
  id: string;
  name: string;
  revoked: boolean;
}

export interface RunnerCredential {
  id: string;
  expires_at: string;
  revoked: boolean;
}

export interface AgentRun {
  id: string;
  task_id: string;
  status: "queued" | "claimed" | "finished" | "failed" | "cancelled";
  progress: string;
  created_at: string;
}

export interface AgentMemberRoster {
  paused: boolean;
  agents: AgentMember[];
}

export interface TenantUser {
  name?: string;
  email?: string;
  tenant_id: string;
  user_id: string;
  role: TenantRole | "agent";
  is_default: boolean;
  is_active: boolean;
  created_at: string;
}

export interface RefreshSession {
  id: string;
  user_id: string;
  created_at: string;
  last_used_at?: string;
  expires_at: string;
  revoked_at?: string;
}

export interface PasskeyBegin {
  ceremony: string;
  options: Record<string, unknown>;
}

/** Display metadata only; the server never returns key material. */
export interface Passkey {
  id: string;
  label: string;
  created_at: string;
  last_used_at?: string;
}

export interface APIToken {
  id: string;
  tenant_id: string;
  user_id: string;
  name: string;
  token_prefix: string;
  last_used_at?: string;
  expires_at?: string;
  revoked_at?: string;
  created_at: string;
}

export interface ProviderKeyField {
  name: string;
  label: string;
  secret: boolean;
  optional?: boolean;
  configured: boolean;
  /** Last four characters of a long secret. */
  last4?: string;
  /** Full value of a non-secret field. */
  value?: string;
  updated_by?: string;
  updated_at?: string;
}

export interface ProviderKeyStatus {
  id: string;
  label: string;
  description?: string;
  /** False for stored values of a provider that is no longer offered. */
  available: boolean;
  configured: boolean;
  fields: ProviderKeyField[];
  acknowledgement?: { acknowledged_by: string; acknowledged_at: string };
}

/** The raw `token` is returned only here, once. */
export interface CreateAPITokenResult {
  token: string;
  api_token: APIToken;
}

export interface SecurityAuditEvent {
  id: string;
  actor_user_id?: string;
  actor_email?: string;
  action: string;
  target_user_id?: string;
  target_email?: string;
  request_ip?: string;
  user_agent?: string;
  metadata?: Record<string, string>;
  created_at: string;
}

export interface UserInvitation {
  id: string;
  tenant_id: string;
  tenant_name?: string;
  email: string;
  role: EditableTenantRole;
  invited_by: string;
  expires_at: string;
  accepted_at?: string;
  created_at: string;
}

export interface CreateInvitationRequest {
  email: string;
  role: EditableTenantRole;
}

export interface CreatedInvitation extends UserInvitation {
  email_sent: boolean;
  invite_url?: string;
}

export interface AcceptInvitationRequest {
  token: string;
  password?: string;
  name?: string;
}


/** A prior chat turn the AI assistant may see. */
export interface AIChatHistoryMessage {
  role: "user" | "assistant";
  content: string;
  attachments?: AIChatAttachment[];
}

export interface AIChatRequest {
  finance_context?: boolean;
  save_conversation?: boolean;
  conversation_id?: string;
  message: string;
  history: AIChatHistoryMessage[];
  page_context?: string;
  agent?: string;
  send_feedback?: boolean;
  feedback_id?: string;
  feedback_page?: string;
  feedback_reply?: boolean;
  attachments?: AIChatAttachment[];
}

/** A record the user attached to a chat turn; the assistant reads it with its tools. */
export interface AIChatAttachment {
  type: 'matter' | 'task';
  id: string;
  label: string;
}

export interface ChatAgent {
  id: string;
  name: string;
  description: string;
  starters: string[];
  enabled: boolean;
  available: boolean;
  /** True when an admin has assigned a provider and model to this agent. */
  assigned?: boolean;
}

export interface AgentModelAssignment {
  agent_id: string;
  provider: string;
  model: string;
  updated_at: string;
}

export interface JournalProposal {
  entry_date: string;
  description: string;
  reference: string;
  lines: { account_code: string; debit: Decimal | string; credit: Decimal | string }[];
}

export interface AIChatReply {
  journal_proposal?: JournalProposal;
  text: string;
  navigate?: { path: string; label: string };
  conversation_id?: string;
  history_save_failed?: boolean;
  feedback_id?: string;
  feedback_preview?: string;
}

export interface AssistantConversation {
  id: string;
  agent: string;
  title: string;
  updated_at: string;
}

export interface AssistantMessage {
  role: "user" | "assistant";
  content?: string;
  attachments?: { type: "matter" | "task"; id: string }[];
}

export interface TenantMembership {
  tenant: Tenant;
  role: string;
  is_default: boolean;
}

/** Default tax code ID per account and per contact; owners with no default are absent. */
export interface Account {
  id: string;
  tenant_id: string;
  code: string;
  name: string;
  account_type: "ASSET" | "LIABILITY" | "EQUITY" | "REVENUE" | "EXPENSE";
  parent_id?: string;
  is_active: boolean;
  is_system: boolean;
  description?: string;
  created_at: string;
}

// Contact types
export type ContactType = "CUSTOMER" | "SUPPLIER" | "BOTH";

export interface FileScope {
  type: "matter" | "task";
  id: string;
  name: string;
}

export interface WorkspaceFile {
  id: string;
  file_name: string;
  content_type: string;
  file_size: number;
  created_at: string;
  scopes: (FileScope & { can_unshare: boolean })[];
  can_share: boolean;
}

export interface Matter {
  id: string;
  tenant_id: string;
  contact_id: string;
  name: string;
  /** Lowercase labels; `sample` marks the firm's sample matter. */
  tags?: string[] | null;
}

export interface SampleMatter {
  matter: Matter;
  tasks: MatterTask[];
}

export interface MatterMetadata {
  reference: string;
  next_key_date: string | null;
  responsible_lawyer_id: string | null;
  /** Code from the firm's practice_areas setting. */
  practice_area: string | null;
}

export interface MatterWorkspaceRow extends Matter, MatterMetadata {
  stage: string | null;
  client_name: string;
  responsible_lawyer_name: string | null;
  outstanding_reviews: number;
}

export interface MatterSearchResult {
  id: string;
  name: string;
  contact_id: string;
  client_name: string;
}

export interface ContactSearchResult {
  id: string;
  name: string;
  contact_type: ContactType;
  email?: string;
}

export interface TaskSearchResult {
  id: string;
  title: string;
  matter_id: string;
  matter_name: string;
  client_name: string;
}

export interface SearchResults {
  matters: MatterSearchResult[];
  contacts: ContactSearchResult[];
  tasks: TaskSearchResult[];
}

export interface TaskBoard {
  id: string;
  tenant_id: string;
  name: string;
}

export interface TaskColumnHandoffInput {
  handler_id?: string;
  instructions?: string;
  review_column_id?: string;
  next_column_id?: string;
  back_column_id?: string;
}

export interface TaskColumn {
  id: string;
  tenant_id: string;
  board_id: string;
  name: string;
  position: number;
  completed: boolean;
  handoff?: TaskColumnHandoffInput & { handler_name?: string; handler_role?: string };
}

export interface TaskTemplateItem {
  column_id: string;
  title: string;
  description: string;
}

export interface TaskTemplate {
  id: string;
  tenant_id: string;
  board_id: string;
  name: string;
  items: TaskTemplateItem[];
}

export interface MatterTask {
  run_status?: "queued" | "claimed" | "failed" | "finished" | "cancelled";
  run_progress?: string;
  high_priority?: boolean;
  pinned?: boolean;
  assignee_name?: string;
  whole_matter?: boolean;
  id: string;
  tenant_id: string;
  contact_id: string;
  matter_id: string;
  board_id: string;
  column_id: string;
  title: string;
  description: string;
  assignee_user_id: string | null;
  due_date: string | null;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface TaskPage {
  items: MatterTask[];
  total: number;
  limit: number;
  offset: number;
}

export type TaskEventField = "creation" | "column" | "assignee" | "due_date" | "whole_matter" | "high_priority" | "handoff";

export interface MatterActivity extends TaskEvent {
  task_id: string;
  task_title: string;
  board_id: string;
  matter_id: string;
  matter_name: string;
  actor_name: string;
  assignee_known: boolean;
  assignee_id: string;
  assignee_name: string;
  mine: boolean;
  status: string;
  completed: boolean;
}

export interface TaskEvent {
  actor_name?: string;
  id: number;
  field: TaskEventField;
  actor_user_id: string;
  occurred_at: string;
  old_value: unknown;
  new_value: unknown;
}

export type DeadlinePeriod = "overdue" | "upcoming";

export type ReviewDecision = "approve" | "request_changes";

export interface SubmitDraftRequest {
  body: string;
  source_refs: string[];
  review_column_id: string;
  approved_column_id: string;
  changes_column_id: string;
  expected_version: number;
}

export interface TaskReview {
  drafts: (Omit<SubmitDraftRequest, "expected_version"> & {
    version: number;
    created_by: string;
    created_at: string;
  })[];
  decisions: {version: number; decision: ReviewDecision; reviewer_id: string; decided_at: string}[];
  can_review: boolean;
}

export interface TaskListFilter {
  incomplete?: boolean;
  pending_review?: boolean;
  needs_my_review?: boolean;
  matter_id?: string;
  board_id?: string;
  column_id?: string;
  assignee?: string;
  due_before?: string;
  due_after?: string;
  limit?: number;
  offset?: number;
}

export interface CreateTaskRequest {
  whole_matter?: boolean;
  board_id: string;
  column_id: string;
  title: string;
  description: string;
  assignee_user_id?: string | null;
  due_date?: string | null;
}

export interface PatchTaskRequest {
  high_priority?: boolean;
  whole_matter?: boolean;
  title?: string;
  description?: string;
  column_id?: string;
  assignee_user_id?: string | null;
  due_date?: string | null;
}

export interface SaveTaskColumnRequest {
  handoff?: TaskColumnHandoffInput;
  name: string;
  position: number;
  completed: boolean;
}

export interface SaveTaskTemplateRequest {
  name: string;
  items: TaskTemplateItem[];
}

export interface Contact {
  id: string;
  tenant_id: string;
  code?: string;
  name: string;
  contact_type: ContactType;
  reg_code?: string;
  email?: string;
  phone?: string;
  address_line1?: string;
  address_line2?: string;
  city?: string;
  postal_code?: string;
  country_code: string;
  is_active: boolean;
  notes?: string;
  /** Lowercase labels; `sample` marks the firm's sample client. */
  tags?: string[] | null;
  created_at: string;
  updated_at: string;
}

export interface CreateContactRequest {
  code?: string;
  name: string;
  contact_type: ContactType;
  reg_code?: string;
  email?: string;
  phone?: string;
  address_line1?: string;
  address_line2?: string;
  city?: string;
  postal_code?: string;
  country_code?: string;
  notes?: string;
}

export interface UpdateContactRequest {
  name?: string;
  reg_code?: string;
  email?: string;
  phone?: string;
  address_line1?: string;
  address_line2?: string;
  city?: string;
  postal_code?: string;
  country_code?: string;
  notes?: string;
  is_active?: boolean;
}

export interface ContactFilter {
  type?: ContactType;
  active_only?: boolean;
  search?: string;
}

export interface ImportContactsRequest {
  csv_content: string;
  file_name?: string;
}

export interface ImportContactsRowError {
  row: number;
  name?: string;
  message: string;
}

export interface ImportContactsResult {
  file_name?: string;
  rows_processed: number;
  contacts_created: number;
  rows_skipped: number;
  errors?: ImportContactsRowError[];
}

// Fixed Asset types























// Email types
export type TemplateType = "invitation";
export type EmailStatus = "PENDING" | "SENT" | "FAILED";

export interface SMTPConfig {
  smtp_host: string;
  smtp_port: number;
  smtp_username: string;
  smtp_password?: string;
  smtp_from_email: string;
  smtp_from_name: string;
  smtp_use_tls: boolean;
  is_default?: boolean;
}

export interface UpdateSMTPConfigRequest {
  smtp_host: string;
  smtp_port: number;
  smtp_username: string;
  smtp_password?: string;
  smtp_from_email: string;
  smtp_from_name: string;
  smtp_use_tls: boolean;
}

export interface TestSMTPResponse {
  success: boolean;
  message: string;
}

export interface EmailLog {
  id: string;
  tenant_id: string;
  email_type: string;
  recipient_email: string;
  recipient_name?: string;
  subject: string;
  status: EmailStatus;
  sent_at?: string;
  error_message?: string;
  related_id?: string;
  created_at: string;
}


// Reminder Rule types
// Banking types
// Cash Flow types
// Balance Confirmation types
// Payment Reminder types
// Plugin Types
export type PluginState = "installed" | "enabled" | "disabled" | "failed";
export type PermissionRisk = "low" | "medium" | "high" | "critical";
export type PermissionCategory = "data" | "system" | "database" | "dangerous";
export type RepositoryType = "github" | "gitlab";

export type BackupState = "ok" | "stale" | "failing" | "not_configured";

export interface BackupRepositoryStatus {
  name: "local" | "offsite";
  configured: boolean;
  result: "ok" | "failed" | "running" | "not_configured";
  last_success_at: string | null;
  last_attempt_at: string | null;
  error_code: string;
}

export interface BackupStatus {
  state: BackupState;
  last_success_at: string | null;
  last_attempt_at: string | null;
  offsite_configured: boolean;
  repositories: BackupRepositoryStatus[];
}

export interface PluginRegistry {
  id: string;
  name: string;
  url: string;
  description?: string;
  is_official: boolean;
  is_active: boolean;
  last_synced_at?: string;
  created_at: string;
  updated_at: string;
}

export interface Plugin {
  id: string;
  name: string;
  display_name: string;
  description?: string;
  version: string;
  repository_url: string;
  repository_type: RepositoryType;
  author?: string;
  license?: string;
  homepage_url?: string;
  state: PluginState;
  granted_permissions: string[];
  manifest: PluginManifest;
  installed_at: string;
  updated_at: string;
}

export interface PluginManifest {
  name: string;
  display_name: string;
  version: string;
  description?: string;
  author?: string;
  license?: string;
  homepage?: string;
  min_app_version?: string;
  permissions: string[];
  backend?: PluginBackendConfig;
  frontend?: PluginFrontendConfig;
  database?: PluginDatabaseConfig;
  settings?: Record<string, unknown>;
}

export interface PluginBackendConfig {
  package?: string;
  entry?: string;
  hooks?: PluginHook[];
  routes?: PluginRoute[];
}

export interface PluginHook {
  event: string;
  handler: string;
}

export interface PluginRoute {
  method: string;
  path: string;
  handler: string;
}

export interface PluginFrontendConfig {
  components?: string;
  navigation?: PluginNavItem[];
  slots?: PluginSlot[];
}

export interface PluginNavItem {
  label: string;
  icon?: string;
  path: string;
  position?: string;
}

export interface PluginSlot {
  name: string;
  component: string;
  label?: string;
  description?: string;
  path?: string;
  kind?: "card" | "link" | "action";
  badge?: string;
  order?: number;
}

export interface PluginDatabaseConfig {
  migrations?: string;
}

export interface PluginPermission {
  name: string;
  category: PermissionCategory;
  risk: PermissionRisk;
  description: string;
}

export interface TenantPlugin {
  id: string;
  tenant_id: string;
  plugin_id: string;
  is_enabled: boolean;
  settings: Record<string, unknown>;
  enabled_at?: string;
  created_at: string;
  updated_at: string;
  plugin?: Plugin;
}

export interface TenantPluginSettings {
  plugin_id: string;
  settings: Record<string, unknown>;
  schema?: Record<string, unknown>;
}

export interface PluginSearchResult {
  plugin: PluginInfo;
  registry: string;
}

export interface PluginInfo {
  name: string;
  display_name: string;
  description?: string;
  repository: string;
  version: string;
  author?: string;
  license?: string;
  tags?: string[];
}

// Cost Center Types
// Interest calculation types
export const api = new ApiClient();
