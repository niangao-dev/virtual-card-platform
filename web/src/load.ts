import { ref, type Ref } from 'vue'
import { request } from '@/api/client'
import { errorText } from '@/format'

/** 取一个接口的数据，带加载错误；连续调用时只保留最后一次的结果。 */
export function useLoad<T>(path: () => string) {
  const data = ref(null) as Ref<T | null>
  const error = ref('')
  let latest = 0
  async function load() {
    const mine = ++latest
    try {
      const v = await request<T>(path())
      if (mine !== latest) return
      data.value = v
      error.value = ''
    } catch (e) {
      if (mine === latest) error.value = errorText(e)
    }
  }
  return { data, error, load }
}
