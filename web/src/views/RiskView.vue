<script setup lang="ts">
import { onMounted } from 'vue'
import { RefreshCw, ShieldAlert, ShieldCheck } from '@lucide/vue'
import type { Risk } from '@/api/types'
import RiskGauge from '@/components/RiskGauge.vue'
import RiskPolicy from '@/components/RiskPolicy.vue'
import { accountStatuses, dateTime } from '@/format'
import { useLoad } from '@/load'

const { data, error, load } = useLoad<Risk>(() => '/risk')
const actions: Record<string, string> = { restrict: '限制账户', ban: '封号', unban: '解除' }
onMounted(load)
</script>

<template>
  <div class="page-head"><h1>安全风控</h1><button type="button" class="outline-btn" @click="load"><RefreshCw :size="14" />刷新</button></div>
  <p v-if="error" class="panel state-row error-text" role="alert">{{ error }}</p>
  <p v-else-if="!data" class="panel state-row muted">加载中…</p>
  <div v-else class="stack">
    <section class="panel pad">
      <header class="block-head">
        <div class="status">
          <component :is="data.status === 'active' ? ShieldCheck : ShieldAlert" :size="22" :class="data.status === 'active' ? 'accent' : 'error-text'" />
          <h2>{{ accountStatuses[data.status].text }}</h2>
        </div>
        <span class="tag" :class="{ bad: data.status !== 'active' }">{{ accountStatuses[data.status].tag }}</span>
      </header>
      <div class="gauges">
        <RiskGauge name="消费失败率" :count="data.stats.declined" :samples="data.stats.settled + data.stats.declined" :min="data.minSamples" :tiers="data.failureTiers" />
        <RiskGauge name="退款率" :count="data.stats.refunds" :samples="data.stats.settled" :min="data.minSamples" :tiers="data.refundTiers" />
      </div>
    </section>
    <RiskPolicy :risk="data" />
    <section class="panel pad">
      <header class="block-head"><h2>处置记录</h2></header>
      <p v-if="!data.events.length" class="state-row muted">暂无处置记录</p>
      <div v-else class="table-wrap">
        <table>
          <thead><tr><th>处置</th><th>原因</th><th class="num">没收金额</th><th>时间</th></tr></thead>
          <tbody><tr v-for="e in data.events" :key="e.id"><td>{{ actions[e.action] }}</td><td data-label="原因">{{ e.reason }}</td><td data-label="没收金额" class="num key">{{ e.seized }} USDT</td><td data-label="时间">{{ dateTime(e.createdAt) }}</td></tr></tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.status {
  display: flex;
  align-items: center;
  gap: 10px;
}
.gauges {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(320px, 100%), 1fr));
  gap: 24px 40px;
}
</style>
