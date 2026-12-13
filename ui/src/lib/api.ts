import type { UserManager } from 'oidc-client-ts'

import { apiMessage } from './apiMessage'
import type { PublicConfig } from './types'

export class ApiError extends Error {
  status: number
  code: string
  /** key names the message in the apiError catalog; message is then translated, and apiMessage is the API's. */
  key?: string
  params?: Record<string, unknown>
  apiMessage: string

  constructor(status: number, code: string, message: string, key?: string, params?: Record<string, unknown>) {
    super(apiMessage(key, params, message))
    this.status = status
    this.code = code
    this.key = key
    this.params = params
    this.apiMessage = message
  }
}

let userManager: UserManager | null = null

// setUserManager wires the OIDC session into API requests.
export function setUserManager(um: UserManager) {
  userManager = um
}

export async function fetchConfig(): Promise<PublicConfig> {
  const res = await fetch('/api/v1/config')
  if (!res.ok) throw new ApiError(res.status, 'config', 'Could not load configuration') // i18n-ignore
  return res.json()
}

async function request(method: string, path: string, body?: BodyInit, headers: HeadersInit = {}): Promise<Response> {
  const user = await userManager?.getUser()
  const res = await fetch(`/api/v1${path}`, {
    method,
    body,
    headers: {
      ...headers,
      ...(user?.access_token ? { Authorization: `Bearer ${user.access_token}` } : {}),
    },
  })
  if (res.status === 401 && userManager) {
    // Session expired or revoked: start a new login and come back here.
    await userManager.removeUser()
    await userManager.signinRedirect({ state: { returnTo: location.pathname + location.search } })
    throw new ApiError(401, 'unauthorized', 'Session expired') // i18n-ignore
  }
  if (!res.ok) {
    let code = 'error'
    let message = res.statusText
    let key: string | undefined
    let params: Record<string, unknown> | undefined
    try {
      const data = await res.json()
      code = data.error?.code ?? code
      message = data.error?.message ?? message
      key = data.error?.key
      params = data.error?.params
    } catch {
      // Non-JSON error body.
    }
    throw new ApiError(res.status, code, message, key, params)
  }
  return res
}

async function json<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await request(
    method,
    path,
    body === undefined ? undefined : JSON.stringify(body),
    body === undefined ? {} : { 'Content-Type': 'application/json' },
  )
  if (res.status === 204 || res.status === 202) return undefined as T
  return res.json()
}

export const api = {
  get: <T>(path: string) => json<T>('GET', path),
  post: <T>(path: string, body?: unknown) => json<T>('POST', path, body ?? {}),
  patch: <T>(path: string, body: unknown) => json<T>('PATCH', path, body),
  put: <T>(path: string, body: unknown) => json<T>('PUT', path, body),
  delete: (path: string) => json<void>('DELETE', path),
  upload: async <T>(path: string, files: File[]): Promise<T> => {
    const form = new FormData()
    for (const f of files) form.append('files', f)
    const res = await request('POST', path, form)
    return res.json()
  },
  /** putFile sends a file as the request body, with its media type. */
  putFile: async <T>(path: string, file: File): Promise<T> =>
    (await request('PUT', path, file, { 'Content-Type': file.type || 'application/octet-stream' })).json(),
  /** blob fetches a binary body, such as an image that needs the access token. */
  blob: async (path: string) => (await request('GET', path)).blob(),
  /** text fetches a text body, such as an original report. */
  text: async (path: string) => (await request('GET', path)).text(),
  download: async (path: string, fallbackName: string) => {
    const res = await request('GET', path)
    const disposition = res.headers.get('Content-Disposition') ?? ''
    const name = /filename="?([^"]+)"?/.exec(disposition)?.[1] ?? fallbackName
    const url = URL.createObjectURL(await res.blob())
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    URL.revokeObjectURL(url)
  },
}

// qs builds a query string, skipping empty values.
export function qs(params: Record<string, string | number | string[] | undefined | null>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (Array.isArray(v)) v.forEach((x) => p.append(k, x))
    else if (v !== undefined && v !== null && v !== '') p.set(k, String(v))
  }
  const s = p.toString()
  return s ? `?${s}` : ''
}
