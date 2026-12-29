export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message)
  }
}

/** 所有后端请求都走这里；失败时抛出 ApiError。 */
export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body) headers.set('Content-Type', 'application/json')

  const res = await fetch(`/api${path}`, { ...init, headers, credentials: 'same-origin' })
  const body = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/auth/') && path !== '/me') {
      // 会话失效或账户被封，整页回到登录
      location.assign(`/login?redirect=${encodeURIComponent(location.pathname + location.search)}`)
    }
    throw new ApiError(res.status, body?.error?.code ?? 'unknown', body?.error?.message ?? '请求失败，请稍后重试')
  }
  return body as T
}

/** 提交编号，后端用它识别重复提交。 */
export const newKey = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('')
