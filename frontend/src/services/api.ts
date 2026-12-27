import { getActiveLocale, globalT } from '../locales'

export interface ProblemErrorDetail {
  message?: string
  location?: string
  value?: unknown
  code?: string
  detected?: string[]
}

function humanizeFieldLocation(location?: string): string {
  if (!location) return ''
  const cleaned = location
    .replace(/^(body|query|path|header)\./i, '')
    .replace(/\[(\d+)\]/g, ' #$1')
    .split('.')
    .filter(Boolean)
    .map((part) =>
      part
        .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
        .replace(/_/g, ' ')
        .trim(),
    )
    .join(' ')
  if (!cleaned) return ''
  return cleaned.charAt(0).toUpperCase() + cleaned.slice(1)
}

function cleanRawBackendError(raw: string): string {
  let msg = raw.trim()
  if (!msg) return ''
  // Strip raw PostgreSQL SQLSTATE suffixes and "ERROR: " prefixes
  msg = msg.replace(/^ERROR:\s*/i, '').replace(/\s*\(SQLSTATE\s+[0-9A-Z]+\)\s*$/i, '')
  if (/invalid input syntax for type inet/i.test(msg)) {
    return globalT('common.errors.invalidIpFormat')
  }
  if (/duplicate key value violates unique constraint/i.test(msg)) {
    return globalT('common.errors.duplicateRecord')
  }
  if (/violates not-null constraint/i.test(msg)) {
    return globalT('common.errors.missingRequiredField')
  }
  if (/violates check constraint/i.test(msg)) {
    return globalT('common.errors.valueOutOfRange')
  }
  return msg
}

export function formatProblemDetails(detail?: string, title?: string, errors?: ProblemErrorDetail[], status?: number): string {
  const details: string[] = []
  if (Array.isArray(errors) && errors.length > 0) {
    for (const item of errors) {
      const m = (item.message || '').trim()
      if (!m) continue
      const field = humanizeFieldLocation(item.location)
      details.push(field ? `${field}: ${m}` : m)
    }
  }
  if (details.length > 0) {
    return details.join(' | ')
  }
  const primary = cleanRawBackendError(detail || title || '')
  if (primary) return primary
  if (status) {
    if (status === 401) return globalT('common.errors.sessionExpired')
    if (status === 403) return globalT('common.errors.forbidden')
    if (status === 404) return globalT('common.errors.notFound')
    if (status === 409) return globalT('common.errors.conflict')
    if (status >= 500) return globalT('common.errors.serverError', { status })
    return globalT('common.errors.requestFailedStatus', { status })
  }
  return globalT('common.errors.requestFailed')
}

export function formatErrorMessage(err: unknown, fallback = globalT('common.errors.unexpected')): string {
  if (err instanceof ApiError) {
    return err.message || fallback
  }
  if (err instanceof TypeError && /fetch|network/i.test(err.message)) {
    return globalT('common.errors.networkUnreachable')
  }
  if (err instanceof Error) {
    const cleaned = cleanRawBackendError(err.message)
    return cleaned || fallback
  }
  if (typeof err === 'string' && err.trim()) {
    return cleanRawBackendError(err)
  }
  return fallback
}

export class ApiError extends Error {
  status: number
  detail: string
  errors?: ProblemErrorDetail[]

  constructor(status: number, detail: string, errors?: ProblemErrorDetail[], title?: string) {
    const formatted = formatProblemDetails(detail, title, errors, status)
    super(formatted)
    this.name = 'ApiError'
    this.status = status
    this.detail = formatted
    this.errors = errors
  }

  isCatchAllAllowedIPs(): boolean {
    if (!this.errors) return false
    return this.errors.some(
      (e) => e.code === 'CATCHALL_ALLOWED_IPS' || e.message === 'CATCHALL_ALLOWED_IPS',
    )
  }
}

/** No clear answer came back (connection lost, server error): the change may have been saved all the same. */
export function mayHaveBeenSaved(err: unknown): boolean {
  return !(err instanceof ApiError && err.status < 500)
}

type TokenGetter = () => string | null
type RefreshFn = () => Promise<string | null>
type SessionDeadGetter = () => boolean

let getAccessToken: TokenGetter = () => null
let refreshAccessToken: RefreshFn = async () => null
let isSessionDead: SessionDeadGetter = () => false
let inflightRefresh: Promise<string | null> | null = null

export function configureApiAuth(getter: TokenGetter, refresher: RefreshFn, deadGetter?: SessionDeadGetter) {
  getAccessToken = getter
  refreshAccessToken = refresher
  isSessionDead = deadGetter || (() => false)
}

// Coalesces concurrent 401 refresh calls into one network round-trip so parallel requests do not race cookie rotation.
async function doRefreshOnce(): Promise<string | null> {
  if (!inflightRefresh) {
    inflightRefresh = refreshAccessToken().finally(() => {
      inflightRefresh = null
    })
  }
  return inflightRefresh
}

// Sends authenticated JSON requests; retries once on 401 after refreshing the access token unless the session is already dead.
export async function apiRequest<T>(
  path: string,
  options: RequestInit & { skipAuth?: boolean; _retried?: boolean } = {},
): Promise<T> {
  const headers = new Headers(options.headers || {})
  if (!headers.has('Accept-Language')) {
    headers.set('Accept-Language', getActiveLocale())
  }
  if (options.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (!options.skipAuth) {
    const token = getAccessToken()
    if (token) {
      headers.set('Authorization', `Bearer ${token}`)
    }
  }

  const resp = await fetch(path, {
    ...options,
    headers,
    credentials: 'include', // sends HttpOnly refresh cookie automatically on /auth/*
  })

  if (resp.status === 401 && !options.skipAuth && !options._retried && !isSessionDead()) {
    const fresh = await doRefreshOnce()
    if (fresh) {
      return apiRequest<T>(path, { ...options, _retried: true })
    }
  }

  if (resp.status === 204 || resp.status === 202) {
    return undefined as T
  }

  const text = await resp.text()
  let parsed: unknown = null
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = { detail: text }
    }
  }

  if (!resp.ok) {
    const p = (parsed || {}) as { detail?: string; title?: string; errors?: ProblemErrorDetail[] }
    throw new ApiError(resp.status, p.detail || '', p.errors, p.title)
  }

  return parsed as T
}
