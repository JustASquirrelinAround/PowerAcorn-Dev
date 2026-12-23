export class RequestFailure extends Error {
  constructor(message: string, readonly status?: number) {
    super(message)
  }
}

export async function apiRequest(path: string, fallback: string, options?: RequestInit): Promise<Response> {
  let response: Response
  try {
    response = await fetch(path, options)
  } catch {
    throw new RequestFailure(fallback)
  }
  if (response.ok) return response

  if (response.headers.get('X-PowerAcorn-Error') === '1' &&
      response.headers.get('Content-Type')?.split(';', 1)[0] === 'text/plain') {
    const message = await response.text().catch(() => '')
    if (message.trim()) throw new RequestFailure(message.trim(), response.status)
  }
  const message = response.status === 401 ? 'Sign in again and retry this action.' :
    response.status === 403 ? 'PowerAcorn could not verify this request. Reopen the page and try again.' : fallback
  throw new RequestFailure(message, response.status)
}

export async function jsonRequest<T>(path: string, fallback: string, options?: RequestInit): Promise<T> {
  const response = await apiRequest(path, fallback, options)
  try {
    return await response.json() as T
  } catch {
    throw new RequestFailure(fallback)
  }
}

export function jsonBody(value: unknown): RequestInit {
  return { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) }
}

export function requestMessage(error: unknown, fallback: string): string {
  return error instanceof RequestFailure ? error.message : fallback
}
