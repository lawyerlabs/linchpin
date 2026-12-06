import type { APIToken, RefreshSession, TenantUser } from "#lib/api.ts";
import * as m from "#lib/paraglide/messages.js";

export function formatRole(role: string): string {
  return role
    .split("_")
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ");
}

export function formatStatus(user: TenantUser): string {
  return user.is_active ? m.common_active() : m.users_suspended();
}

export function isActiveSession(session: RefreshSession): boolean {
  if (session.revoked_at) {
    return false;
  }
  const expiresAt = new Date(session.expires_at);
  return !Number.isNaN(expiresAt.getTime()) && expiresAt.getTime() > Date.now();
}

export function isActiveToken(token: APIToken): boolean {
  if (token.revoked_at) {
    return false;
  }
  if (!token.expires_at) {
    return true;
  }
  const expiresAt = new Date(token.expires_at);
  return !Number.isNaN(expiresAt.getTime()) && expiresAt.getTime() > Date.now();
}

export function formatSecurityAction(action: string): string {
  return action
    .split("_")
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(" ");
}

export function formatMetadata(
  metadata: Record<string, string> | undefined,
): string {
  const entries = Object.entries(metadata || {}).filter(([, value]) => value);
  if (entries.length === 0) {
    return "-";
  }

  return entries
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([key, value]) => `${formatSecurityAction(key)}: ${value}`)
    .join(", ");
}

export function formatDateTime(value: string | undefined): string {
  if (!value) {
    return "-";
  }

  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value;
  }

  return new Intl.DateTimeFormat(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(parsed);
}
