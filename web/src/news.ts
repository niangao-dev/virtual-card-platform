import { computed, ref } from 'vue'
import { request } from '@/api/client'
import type { Announcement } from '@/api/types'

/** 公告在顶栏和总览页共用一份。 */
export const news = ref<Announcement[]>([])
export const unread = computed(() => news.value.filter((n) => n.unread).length)

export async function loadNews() {
  news.value = await request<Announcement[]>('/announcements').catch(() => [])
}

export async function markNewsRead() {
  const id = news.value[0]?.id
  if (!unread.value || !id) return
  // 标记失败时保留未读，下次再试
  await request('/announcements/read', { method: 'POST', body: JSON.stringify({ id }) })
    .then(() => news.value.forEach((n) => (n.unread = false)))
    .catch(() => {})
}
