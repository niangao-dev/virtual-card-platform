import { ref } from 'vue'
import { ApiError, request } from '@/api/client'
import type { Me } from '@/api/types'

export const user = ref<Me | null>(null)
let loaded = false

/** 重新取用户信息和余额；会话失效时 user 变为 null。 */
export async function refreshUser(): Promise<Me | null> {
  try {
    user.value = await request<Me>('/me')
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 401)) throw e
    user.value = null
  }
  loaded = true
  return user.value
}

/** 首次进入时向后端确认登录状态，之后直接用内存里的结果。 */
export const loadUser = async () => (loaded ? user.value : refreshUser())

export async function signIn(path: '/auth/login' | '/auth/register', form: Record<string, string>) {
  await request(path, { method: 'POST', body: JSON.stringify(form) })
  await refreshUser()
}

export async function signOut() {
  await request('/auth/logout', { method: 'POST' })
  user.value = null
}
