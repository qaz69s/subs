import { t } from './i18n'

export class ApiError extends Error {
  constructor(message, { status = 0, code = '', issues = null, retryAfter = 0 } = {}) {
    super(message)
    this.status = status
    this.code = code
    this.issues = issues
    this.retryAfter = retryAfter
  }
}

// Last good copy of list pages, kept for this browser tab, so a refresh can
// paint straight away and update quietly when the network answers.
const CACHE_PREFIX = 'clash-sub.cache:'
const CACHED = new Set(['/stats', '/nodes', '/subs', '/templates', '/settings', '/sources', '/update', '/logs?limit=200'])
export function peek(path) {
  try { const v = sessionStorage.getItem(CACHE_PREFIX + path); return v ? JSON.parse(v) : null } catch { return null }
}
function remember(path, data) {
  if (!CACHED.has(path)) return
  try { sessionStorage.setItem(CACHE_PREFIX + path, JSON.stringify(data)) } catch { /* full or private mode */ }
}
export function clearCache() {
  try { Object.keys(sessionStorage).filter((k) => k.startsWith(CACHE_PREFIX)).forEach((k) => sessionStorage.removeItem(k)) } catch { /* ignore */ }
}

let onUnauthorized = () => {}
export function setUnauthorizedHandler(fn) { onUnauthorized = fn }

async function request(method, path, body, { raw = false } = {}) {
  const opts = { method, headers: { Accept: 'application/json' }, credentials: 'same-origin' }
  if (method !== 'GET') opts.headers['X-Requested-With'] = 'clash-sub' // CSRF header
  if (body !== undefined) {
    if (typeof body === 'string') {
      opts.body = body
      opts.headers['Content-Type'] = 'application/json'
    } else {
      opts.body = JSON.stringify(body)
      opts.headers['Content-Type'] = 'application/json'
    }
  }
  let res
  try {
    res = await fetch('/api' + path, opts)
  } catch {
    throw new ApiError(t('common.networkError'))
  }
  if (raw && res.ok) return res
  let data = null
  const ct = res.headers.get('content-type') || ''
  if (ct.includes('application/json')) {
    try { data = await res.json() } catch { data = null }
  }
  if (!res.ok) {
    if (res.status === 401 && path !== '/auth/login') { clearCache(); onUnauthorized() }
    throw new ApiError((data && data.error) || `${t('common.unknownError')} (HTTP ${res.status})`, {
      status: res.status, code: data && data.code, issues: data && data.issues, retryAfter: data && data.retry_after,
    })
  }
  if (method === 'GET') remember(path, data)
  return data
}

export const api = {
  get: (p) => request('GET', p),
  post: (p, b) => request('POST', p, b === undefined ? {} : b),
  patch: (p, b) => request('PATCH', p, b),
  del: (p) => request('DELETE', p),
  raw: (method, p, b) => request(method, p, b, { raw: true }),
}
