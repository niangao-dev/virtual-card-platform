<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ArrowDownToLine, Clock, CreditCard, ShoppingBag } from '@lucide/vue'
import type { LedgerRow, Page, TransactionRow } from '@/api/types'
import { dateTime, ledgerKinds, txKinds, txStatuses } from '@/format'
import { useLoad } from '@/load'

const props = defineProps<{ hidden: boolean }>()
const ledger = useLoad<Page<LedgerRow>>(() => '/ledger?page=1')
const spend = useLoad<Page<TransactionRow>>(() => '/transactions?page=1&q=')
const filter = ref<'' | 'out' | 'in'>('')
const filters = [['', '全部'], ['out', '支出'], ['in', '入账']] as const

/** 只有已完成的交易才算进出，处理中和失败的不带正负号。 */
function direction(t: TransactionRow) {
  if (t.status !== 'settled' || !Number(t.amount)) return ''
  return ['authorization', 'settlement'].includes(t.kind) ? 'out' : 'in'
}
const rows = computed(() => {
  // 冻结和解冻不是真的进出，不列
  const wallet = (ledger.data.value?.list ?? []).filter((r) => Number(r.availableDelta) && r.kind !== 'freeze' && r.kind !== 'unfreeze').map((r) => {
    const out = r.availableDelta.startsWith('-')
    return {
      key: `l${r.id}`, at: r.createdAt, title: ledgerKinds[r.kind] ?? r.kind, note: '钱包', dir: out ? 'out' : 'in',
      amount: r.availableDelta.replace('-', ''), unit: 'USDT', icon: out ? CreditCard : ArrowDownToLine, to: '/app/wallet',
    }
  })
  const cards = (spend.data.value?.list ?? []).map((t) => ({
    key: `t${t.id}`, at: t.createdAt, title: t.merchant || txKinds[t.kind] || t.kind, note: `${t.card} · ${txStatuses[t.status]}`, dir: direction(t),
    amount: t.amount.replace('-', ''), unit: t.currency, icon: t.status === 'pending' ? Clock : ShoppingBag, to: '/app/transactions',
  }))
  return [...wallet, ...cards].filter((r) => !filter.value || r.dir === filter.value)
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at)).slice(0, 5)
})
const error = computed(() => ledger.error.value || spend.error.value)
const ready = computed(() => ledger.data.value && spend.data.value)
const text = (r: { dir: string; amount: string; unit: string }) =>
  props.hidden ? '••••' : `${r.dir === 'out' ? '−' : r.dir === 'in' ? '+' : ''}${r.amount} ${r.unit}`

function load() {
  ledger.load()
  spend.load()
}
onMounted(load)
</script>

<template>
  <section class="panel pad">
    <header class="block-head">
      <div><h2>近期动态</h2><small class="muted">最近的卡片交易和钱包流水</small></div>
      <div class="segment" role="group" aria-label="动态类型">
        <button v-for="[k, name] in filters" :key="k" type="button" :aria-pressed="filter === k" @click="filter = k">{{ name }}</button>
      </div>
    </header>
    <p v-if="error" class="state-row error-text" role="alert">{{ error }} <button type="button" class="link" @click="load">重试</button></p>
    <p v-else-if="!ready" class="state-row muted">加载中…</p>
    <p v-else-if="!rows.length" class="state-row muted">还没有{{ filter === 'out' ? '支出' : filter === 'in' ? '入账' : '动态' }}</p>
    <ul v-else>
      <li v-for="r in rows" :key="r.key">
        <RouterLink :to="r.to">
          <span class="icon"><component :is="r.icon" :size="16" /></span>
          <p><strong>{{ r.title }}</strong><small class="muted">{{ r.note }} · {{ dateTime(r.at) }}</small></p>
          <b :class="{ accent: r.dir === 'in' && !hidden }">{{ text(r) }}</b>
        </RouterLink>
      </li>
    </ul>
    <p v-if="ready && !error" class="more"><RouterLink to="/app/transactions" class="link">全部交易</RouterLink><RouterLink to="/app/wallet" class="link">钱包流水</RouterLink></p>
  </section>
</template>

<style scoped>
li a {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 0 -8px;
  padding: 11px 8px;
  border-radius: 12px;
}
li a:hover {
  background: var(--raised);
}
.icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
  background: var(--raised);
  border-radius: 9px;
}
li p {
  display: grid;
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
b {
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.more {
  display: flex;
  gap: 20px;
  margin-top: 10px;
  padding-top: 12px;
  border-top: 1px solid var(--line);
}
</style>
