export async function requestAPI(
  apiBase: string,
  token: string,
  method: string,
  path: string,
  body?: unknown
): Promise<unknown> {
  const url = `${apiBase}${path}`;
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  };

  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }

  const response = await fetch(url, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined,
  });

  if (!response.ok) {
    const error = await response.text();
    throw new Error(`API error (${response.status}): ${error}`);
  }

  return response.status === 204 ? null : response.json();
}
