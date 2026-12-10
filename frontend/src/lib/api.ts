export class APIError extends Error {
  constructor(public status: number, public code: string, message: string, public field?: string) { super(message); }
}
export async function api<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, { ...init, headers: { ...(init?.body && !(init.body instanceof FormData) ? { 'Content-Type': 'application/json' } : {}), ...init?.headers } });
  if (!response.ok) {
    const body = await response.json().catch(() => ({ code: 'http_error', message: response.statusText }));
    throw new APIError(response.status, body.code || 'http_error', body.message || response.statusText, body.field);
  }
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}
export function multipart(files: File[]): FormData { const data = new FormData(); files.forEach(file => data.append('files', file, file.name)); return data; }
export function errorMessage(error: unknown): string { return error instanceof Error ? error.message : String(error); }
