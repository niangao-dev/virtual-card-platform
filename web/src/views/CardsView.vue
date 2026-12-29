<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { LayoutGrid, List, Plus, Search } from '@lucide/vue'
import { request } from '@/api/client'
import type { CardOp, CardOrder, CardRow } from '@/api/types'
import CardActions from '@/components/CardActions.vue'
import CardFace from '@/components/CardFace.vue'
import CardOperation from '@/components/CardOperation.vue'
import CardSecret, { type Secret } from '@/components/CardSecret.vue'
import { cardStatuses, dateTime, errorText, statusTone } from '@/format'
import { useLoad } from '@/load'
import { refreshUser } from '@/session'

const { data, error, load } = useLoad<{ cards: CardRow[]; orders: CardOrder[]; ops: CardOp[]; refundFeePercent: number }>(() => '/cards')
const VIEW = 'cards-view'
const gallery = ref(localStorage.getItem(VIEW) !== 'list')
watch(gallery, (v) => localStorage.setItem(VIEW, v ? 'gallery' : 'list'))
const statuses = [['', '全部'], ['active', '正常'], ['frozen', '已冻结'], ['deleted', '已销卡']]
const search = ref('')
const status = ref('')
const operating = ref<{ card: CardRow; kind: CardOp['kind'] } | null>(null)
const failure = ref('')
const busy = ref(0)
const secret = ref<{ id: number; value: Secret; left: number } | null>(null)

const shown = computed(() => data.value?.cards.filter((c) =>
  (status.value ? c.status === status.value : c.status !== 'deleted') && `${c.bin} ${c.last4} ${c.note}`.toLowerCase().includes(search.value.trim().toLowerCase())) ?? [])
const count = (s: string) => data.value?.cards.filter((c) => c.status === s).length ?? 0
const inProgress = (c: CardRow) => data.value?.ops.some((o) => o.cardId === c.id && o.status === 'pending') ?? false
const pending = computed(() => data.value ? [...data.value.orders, ...data.value.ops].filter((o) => o.status === 'pending').length : 0)
const opNames = { topup: '卡片充值', refund: '卡片退款', delete: '销卡' }
const opStates = { pending: '处理中', success: '已完成', failed: '失败' }
function opText(o: CardOp) {
  if (o.kind !== 'topup' && o.status === 'success') return `退回 ${o.credited} USDT`
  return o.kind === 'delete' ? '' : `${o.amount} USDT`
}

async function operated() {
  operating.value = null
  await Promise.all([load(), refreshUser().catch(() => {})])
}
async function act(c: CardRow, run: () => Promise<void>) {
  busy.value = c.id
  failure.value = ''
  try {
    await run()
  } catch (e) {
    failure.value = errorText(e)
  } finally {
    busy.value = 0
  }
}
const freeze = (c: CardRow) => act(c, async () => {
  await request(`/cards/${c.id}/freeze`, { method: 'POST', body: JSON.stringify({ frozen: c.status === 'active' }) })
  await load()
})
function toggleSecret(c: CardRow) {
  if (secret.value?.id === c.id) secret.value = null
  else reveal(c)
}
const reveal = (c: CardRow) => act(c, async () => {
  secret.value = { id: c.id, value: await request<Secret>(`/cards/${c.id}/reveal`, { method: 'POST', body: '{}' }), left: 45 }
})

let tick = 0
const timer = setInterval(() => {
  if (secret.value && --secret.value.left <= 0) secret.value = null
  if (pending.value && ++tick % 5 === 0) load()
}, 1000)
watch(pending, (now, before) => now < before && refreshUser().catch(() => {}))
onMounted(load)
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div class="page-head">
    <h1>虚拟卡包</h1>
    <div class="tools">
      <div class="segment" role="group" aria-label="显示方式">
        <button type="button" :aria-pressed="gallery" @click="gallery = true"><LayoutGrid :size="14" />画廊</button>
        <button type="button" :aria-pressed="!gallery" @click="gallery = false"><List :size="14" />列表</button>
      </div>
      <RouterLink to="/app/cards/open" class="primary"><Plus :size="16" />开通新卡</RouterLink>
    </div>
  </div>
  <CardOperation v-if="operating" :card="operating.card" :kind="operating.kind" :fee-percent="data?.refundFeePercent ?? 0" @close="operating = null" @done="operated" />
  <p v-if="error" class="panel state-row error-text" role="alert">{{ error }}</p>
  <p v-else-if="!data" class="panel state-row muted">加载中…</p>
  <div v-else class="stack">
    <p v-if="failure" class="error-text" role="alert">{{ failure }}</p>
    <section v-if="data.orders.length || data.ops.length" class="panel orders" aria-live="polite">
      <p v-for="o in data.orders" :key="o.id">
        <span class="tag" :class="statusTone(o.status) || 'wait'">{{ o.status === 'failed' ? '开卡失败' : '开卡中' }}</span>
        {{ o.productCode }} · {{ o.amount }} USDT · {{ dateTime(o.createdAt) }} <span class="muted">{{ o.message }}</span>
      </p>
      <p v-for="o in data.ops" :key="`op${o.id}`">
        <span class="tag" :class="statusTone(o.status)">{{ opNames[o.kind] }}{{ opStates[o.status] }}</span>
        <code>{{ o.card }}</code> {{ opText(o) }} · {{ dateTime(o.createdAt) }} <span class="muted">{{ o.message }}</span>
      </p>
    </section>
    <div class="filters">
      <label class="search"><Search :size="16" /><input v-model="search" class="field" type="search" aria-label="搜索卡片" placeholder="尾号、备注或 BIN" /></label>
      <div class="chips" role="group" aria-label="卡片状态"><button v-for="[k, name] in statuses" :key="k" type="button" class="chip" :aria-pressed="status === k" @click="status = k">{{ name }}</button></div>
      <small class="muted">共 {{ count('active') + count('frozen') }} 张，正常 {{ count('active') }} 张</small>
    </div>
    <div v-if="!shown.length" class="panel state-row muted">
      <p>{{ data.cards.length ? '没有符合条件的卡片' : '还没有卡片' }}</p>
      <RouterLink v-if="!data.cards.length" to="/app/cards/open" class="primary first"><Plus :size="16" />开通新卡</RouterLink>
    </div>
    <div v-else-if="gallery" class="gallery">
      <article v-for="c in shown" :key="c.id" class="panel">
        <CardFace :last4="c.last4" :status="c.status" :holder="c.holder" :network="c.network" :balance="c.balance" />
        <p class="meta"><strong>{{ c.note || `BIN ${c.bin}` }}</strong><small class="muted">{{ dateTime(c.createdAt) }} 开卡</small></p>
        <CardSecret v-if="secret?.id === c.id" :secret="secret.value" :left="secret.left" />
        <CardActions :card="c" :busy="busy === c.id" :in-progress="inProgress(c)" :revealed="secret?.id === c.id" @reveal="toggleSecret(c)" @freeze="freeze(c)" @operate="(kind) => (operating = { card: c, kind })" />
      </article>
    </div>
    <section v-else class="panel pad">
      <div class="table-wrap">
        <table>
          <thead><tr><th>卡号 / 备注</th><th>卡组织</th><th>状态</th><th class="num">余额</th><th>开卡时间</th><th>操作</th></tr></thead>
          <tbody>
            <template v-for="c in shown" :key="c.id">
              <tr>
                <td><code>{{ c.bin }}******{{ c.last4 }}</code><br /><small class="muted">{{ c.note || c.holder }}</small></td>
                <td data-label="卡组织">{{ c.network || '—' }}</td>
                <td data-label="状态"><span class="tag" :class="{ idle: c.status !== 'active' }">{{ cardStatuses[c.status] }}</span></td>
                <td data-label="余额" class="num key"><strong>{{ c.balance }} USDT</strong></td><td data-label="开卡时间">{{ dateTime(c.createdAt) }}</td>
                <td data-label="操作" class="wide"><CardActions :card="c" :busy="busy === c.id" :in-progress="inProgress(c)" :revealed="secret?.id === c.id" @reveal="toggleSecret(c)" @freeze="freeze(c)" @operate="(kind) => (operating = { card: c, kind })" /></td>
              </tr>
              <tr v-if="secret?.id === c.id"><td colspan="6" class="wide"><CardSecret :secret="secret.value" :left="secret.left" /></td></tr>
            </template>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.tools,
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.filters small {
  margin-left: auto;
}
.search {
  flex: 1 1 260px;
  max-width: 420px;
}
.orders {
  display: grid;
  gap: 8px;
  padding: 14px 16px;
  overflow-wrap: anywhere;
}
.orders .tag {
  margin-right: 6px;
}
.first {
  margin-top: 16px;
}
.gallery {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(320px, 100%), 1fr));
  gap: 20px;
}
.gallery article {
  display: grid;
  gap: 12px;
  align-content: start;
  padding: 12px 12px 14px;
}
.gallery article > :not(:first-child) {
  margin-inline: 6px;
}
.meta {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 4px 12px;
  overflow-wrap: anywhere;
}
</style>
