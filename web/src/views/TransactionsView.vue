<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Search } from '@lucide/vue'
import type { Page, TransactionRow } from '@/api/types'
import PagerBar from '@/components/PagerBar.vue'
import { dateTime, statusTone, txKinds, txStatuses } from '@/format'
import { useLoad } from '@/load'

const input = ref('')
const search = ref('')
const page = ref(1)
const { data, error, load } = useLoad<Page<TransactionRow>>(() => `/transactions?page=${page.value}&q=${encodeURIComponent(search.value)}`)
function query() {
  search.value = input.value
  if (page.value === 1) load()
  else page.value = 1
}
watch(page, load)
onMounted(load)
</script>

<template>
  <div class="page-head"><h1>交易记录</h1></div>
  <section class="panel pad">
    <header class="block-head">
      <h2>交易流水</h2>
      <form @submit.prevent="query">
        <label class="search"><Search :size="16" /><input v-model="input" class="field" type="search" aria-label="搜索交易" placeholder="商户、卡号后四位或 BIN" /></label><button class="primary">查询</button>
      </form>
    </header>
    <p v-if="error" class="state-row error-text" role="alert">{{ error }}</p>
    <p v-else-if="!data" class="state-row muted">加载中…</p>
    <p v-else-if="!data.total" class="state-row muted">没有交易记录</p>
    <template v-else>
      <div class="table-wrap">
        <table>
          <thead><tr><th>商户 / 卡片</th><th>类型</th><th>状态</th><th>时间</th><th class="num">金额</th><th class="num">费用</th></tr></thead>
          <tbody>
            <tr v-for="t in data.list" :key="t.id">
              <td><strong>{{ t.merchant || '—' }}</strong><br /><small class="muted"><code>{{ t.card }}</code></small></td><td data-label="类型">{{ txKinds[t.kind] ?? t.kind }}</td>
              <td data-label="状态"><span class="tag" :class="statusTone(t.status)">{{ txStatuses[t.status] }}</span></td><td data-label="时间">{{ dateTime(t.createdAt) }}</td>
              <td data-label="金额" class="num key"><strong>{{ t.amount }} {{ t.currency }}</strong></td><td data-label="费用" class="num">{{ t.fee }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <PagerBar v-model="page" :total="data.total" />
    </template>
  </section>
</template>

<style scoped>
form {
  display: flex;
  flex: 1 1 260px;
  gap: 10px;
  max-width: 440px;
}
</style>
