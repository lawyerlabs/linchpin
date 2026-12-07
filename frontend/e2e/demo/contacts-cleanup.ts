import type { Page } from "@playwright/test";

export interface CreatedContact {
  id: string;
  origin: string;
}

/** Fail closed: cleanup only ever targets an explicitly configured API origin. */
export function resolveConfiguredApiOrigin(env: NodeJS.ProcessEnv): string {
  const raw = env.PUBLIC_API_URL?.trim();
  if (!raw) {
    throw new Error(
      "PUBLIC_API_URL must be set explicitly for contacts cleanup",
    );
  }
  return new URL(raw).origin;
}

export async function deleteCreatedContacts(
  page: Page,
  tenantId: string,
  apiOrigin: string,
  created: CreatedContact[],
) {
  if (created.length === 0) return;
  const mismatch = created.find((c) => c.origin !== apiOrigin);
  if (mismatch) {
    throw new Error(
      `contact ${mismatch.id} was created on ${mismatch.origin}, expected ${apiOrigin}; no DELETE sent`,
    );
  }
  const accessToken = await page.evaluate(() =>
    localStorage.getItem("access_token"),
  );
  const failures: string[] = [];
  for (const { id } of created) {
    const response = await page.request.delete(
      `${apiOrigin}/api/v1/tenants/${tenantId}/contacts/${id}`,
      { headers: { Authorization: `Bearer ${accessToken}` } },
    );
    if (!response.ok()) failures.push(`${id}=${response.status()}`);
  }
  if (failures.length > 0) {
    throw new Error(`contact cleanup DELETE failed: ${failures.join(", ")}`);
  }
}
