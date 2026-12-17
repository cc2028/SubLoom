const TOKEN_STORAGE_KEY = 'subloom_auth_token'

const RAW_API_BASE_URL = (import.meta.env.VITE_API_BASE_URL ?? '').trim()
export const API_BASE_URL =
  RAW_API_BASE_URL === '/' || RAW_API_BASE_URL.toLowerCase() === 'same-origin'
    ? ''
    : (RAW_API_BASE_URL || 'http://127.0.0.1:7901').replace(/\/+$/, '')

export function buildApiUrl(path: string): string {
  if (/^https?:\/\//i.test(path)) {
    return path
  }
  const normalized = path.startsWith('/') ? path : `/${path}`
  return `${API_BASE_URL}${normalized}`
}

export function getSubUrl(shortId: string, baseOverride?: string, target?: 'mihomo' | 'singbox' | 'v2ray'): string {
  const fallbackBase = API_BASE_URL || (typeof window !== 'undefined' ? window.location.origin : '')
  const base = (baseOverride && baseOverride.trim() ? baseOverride.trim() : fallbackBase).replace(/\/+$/, '')
  const url = `${base}/sub/${shortId}`
  if (target === 'mihomo') return `${url}?t=m`
  if (target === 'singbox') return `${url}?t=s`
  if (target === 'v2ray') return `${url}?t=v`
  return url
}

export function getAuthToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_STORAGE_KEY)
  } catch {
    return null
  }
}

export function setAuthToken(token: string | null) {
  try {
    if (token) {
      localStorage.setItem(TOKEN_STORAGE_KEY, token)
    } else {
      localStorage.removeItem(TOKEN_STORAGE_KEY)
    }
  } catch {
    // ignore storage errors in restricted contexts
  }
}

export class ApiError extends Error {
  status: number
  data?: any
  constructor(message: string, status: number, data?: any) {
    super(message)
    this.status = status
    this.data = data
  }
}

let unauthorizedHandler: (() => void) | null = null
export function setUnauthorizedHandler(fn: () => void) {
  unauthorizedHandler = fn
}

export async function apiRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const token = getAuthToken()
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
    ...(options.headers as Record<string, string> | undefined),
  }

  const resp = await fetch(buildApiUrl(path), {
    ...options,
    headers,
  })

  if (resp.status === 401 && !path.startsWith('/api/auth/')) {
    setAuthToken(null)
    unauthorizedHandler?.()
  }

  const text = await resp.text()
  let data: any = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = text
  }

  if (!resp.ok) {
    const msg = (data && typeof data === 'object' && data.error) ? data.error : `请求失败 (${resp.status})`
    throw new ApiError(msg, resp.status, data)
  }

  return data as T
}

export async function streamSSE(
  path: string,
  options: {
    onEvent: (eventName: string, data: any) => void
    signal?: AbortSignal
  },
): Promise<void> {
  const token = getAuthToken()
  const resp = await fetch(buildApiUrl(path), {
    method: 'GET',
    headers: {
      Accept: 'text/event-stream',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    signal: options.signal,
  })

  if (resp.status === 401) {
    setAuthToken(null)
    unauthorizedHandler?.()
    throw new ApiError('未登录或登录已过期', 401)
  }

  if (!resp.ok || !resp.body) {
    throw new ApiError(`测速流连接失败 (${resp.status})`, resp.status)
  }

  const reader = resp.body.getReader()
  const decoder = new TextDecoder('utf-8')
  let buffer = ''

  const processBlock = (block: string) => {
    const lines = block.split(/\r?\n/)
    let eventName = 'message'
    const dataLines: string[] = []
    for (const line of lines) {
      if (!line || line.startsWith(':')) continue
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim()
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trimStart())
      }
    }
    if (dataLines.length === 0) return
    const raw = dataLines.join('\n')
    try {
      options.onEvent(eventName, JSON.parse(raw))
    } catch {
      options.onEvent(eventName, raw)
    }
  }

  while (true) {
    const { value, done } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    const normalized = buffer.replace(/\r\n/g, '\n')
    const parts = normalized.split('\n\n')
    buffer = parts.pop() || ''
    for (const part of parts) {
      if (part.trim()) processBlock(part)
    }
  }
  if (buffer.trim()) {
    processBlock(buffer)
  }
}

export const api = {
  get: <T>(path: string) => apiRequest<T>(path, { method: 'GET' }),
  post: <T>(path: string, body?: any) =>
    apiRequest<T>(path, { method: 'POST', body: body !== undefined ? JSON.stringify(body) : undefined }),
  put: <T>(path: string, body?: any) =>
    apiRequest<T>(path, { method: 'PUT', body: body !== undefined ? JSON.stringify(body) : undefined }),
  del: <T>(path: string) => apiRequest<T>(path, { method: 'DELETE' }),
}
