<script setup lang="ts">
import { computed, ref } from 'vue'
import type { TrendDay } from '@/api/types'
import { cents, fromCents } from '@/format'

const props = defineProps<{ days: TrendDay[]; hidden?: boolean }>()
const income = ref(false)
const picked = ref<string | null>(null)

const rows = computed(() => props.days.map((d) => ({ day: d.day, value: income.value ? d.income : d.expense })))
const total = computed(() => rows.value.reduce((n, d) => n + cents(d.value), 0))
const used = computed(() => rows.value.filter((d) => cents(d.value) > 0))
const peak = computed(() => rows.value.reduce((a, b) => (cents(b.value) > cents(a.value) ? b : a), rows.value[0]))
const height = (v: string) => `${(cents(v) / cents(peak.value.value)) * 100}%`
// 默认看最高的一天，点柱子换成那一天
const shown = computed(() => rows.value.find((d) => d.day === picked.value) ?? peak.value)
const share = computed(() => `${Math.round((cents(shown.value.value) / total.value) * 100)}%`)
const money = (v: string) => (props.hidden ? '••••' : v)
const label = (i: number) => (rows.value.length - 1 - i) % 7 === 0
</script>

<template>
  <section class="panel pad">
    <header class="block-head">
      <div><h2>近 {{ days.length }} 天资金流向</h2><small class="muted">北京时间，不含冻结和解冻</small></div>
      <div class="segment" role="group" aria-label="资金方向">
        <button type="button" :aria-pressed="!income" @click="income = false">流出</button>
        <button type="button" :aria-pressed="income" @click="income = true">流入</button>
      </div>
    </header>
    <small class="muted">{{ income ? '流入' : '流出' }}合计</small>
    <p class="total">{{ money(fromCents(total)) }} <small class="muted">USDT</small></p>
    <p v-if="!total" class="state-row muted">这段时间没有{{ income ? '流入' : '流出' }}</p>
    <template v-else>
      <p class="facts muted"><span>活跃天数 <b>{{ used.length }} / {{ days.length }}</b></span><span>最高单日 <b>{{ money(peak.value) }}</b> USDT</span></p>
      <div class="plot">
        <button
          v-for="(d, i) in rows" :key="d.day" type="button" :class="{ on: d.day === shown.day }"
          :aria-label="`${d.day}，${money(d.value)} USDT`" :aria-pressed="d.day === shown.day"
          @click="picked = d.day" @mouseenter="picked = d.day" @focus="picked = d.day"
        >
          <span class="bar"><i :style="{ height: height(d.value) }" /></span>
          <small class="muted">{{ label(i) ? d.day.slice(5) : '' }}</small>
        </button>
      </div>
      <p class="day" aria-live="polite"><strong>{{ shown.day }}</strong><span class="muted">占 {{ share }}</span><b>{{ money(shown.value) }} USDT</b></p>
    </template>
  </section>
</template>

<style scoped>
.total {
  font-size: 24px;
  font-weight: 700;
  line-height: 1.3;
}
.facts {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 20px;
  margin: 8px 0 20px;
  font-size: 13px;
}
.facts b {
  color: var(--text);
}
.plot {
  display: flex;
}
.plot button {
  flex: 1;
  min-width: 0;
}
.bar {
  display: flex;
  align-items: flex-end;
  height: 130px;
  padding: 0 14%;
  border-bottom: 1px solid var(--line-strong);
  border-radius: 6px 6px 0 0;
}
.on .bar {
  background: var(--accent-soft);
}
.bar i {
  width: 100%;
  border-radius: 4px 4px 0 0;
  background: var(--button);
}
.plot small {
  display: flex;
  justify-content: center;
  height: 22px;
  padding-top: 4px;
  white-space: nowrap;
}
.plot button:last-child small {
  justify-content: flex-end;
}
.day {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
  padding: 10px 14px;
  background: var(--raised);
  border: 1px solid var(--line);
  border-radius: 12px;
  font-size: 13px;
}
.day b {
  margin-left: auto;
}
</style>
