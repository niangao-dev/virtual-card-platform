<script setup lang="ts">
import { computed } from 'vue'
import type { Tier } from '@/api/types'

const props = defineProps<{ name: string; count: number; samples: number; min: number; tiers: Tier[] }>()
const percent = computed(() => (props.samples ? (props.count / props.samples) * 100 : 0))
const last = computed(() => props.tiers[props.tiers.length - 1])
// 刻度右端留出最高档之后的一段
const max = computed(() => Math.min(100, last.value.percent * 1.3))
const zones = computed(() => [
  { name: '安全', tone: 'safe', size: props.tiers[0].percent },
  { name: '警戒', tone: 'warn', size: last.value.percent - props.tiers[0].percent },
  { name: last.value.name, tone: 'bad', size: max.value - last.value.percent },
])
const left = computed(() => `${Math.min(100, (percent.value / max.value) * 100)}%`)
</script>

<template>
  <div>
    <p class="row"><span class="muted">{{ name }} <strong>{{ samples ? `${percent.toFixed(2)}%` : '—' }}</strong></span><span class="muted">{{ last.name }}线 <b>{{ last.percent }}%</b></span></p>
    <div class="bar" role="img" :aria-label="`${name} ${percent.toFixed(2)}%，${last.name}线 ${last.percent}%`">
      <span v-for="z in zones" :key="z.tone" :class="z.tone" :style="{ flexGrow: z.size }" /><i :style="{ left }" />
    </div>
    <div class="names" aria-hidden="true"><small v-for="z in zones" :key="z.tone" :style="{ flexGrow: z.size }">{{ z.name }}</small></div>
    <small class="muted">{{ samples < min ? `满 ${min} 笔后开始计算，目前 ${samples} 笔` : `${count} / ${samples} 笔` }}</small>
  </div>
</template>

<style scoped>
.row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
}
strong {
  margin-left: 4px;
  color: var(--text);
  font-size: 18px;
}
b {
  color: var(--text);
}
.bar {
  position: relative;
  display: flex;
  gap: 4px;
  margin: 10px 8px 8px;
}
.bar span {
  flex-basis: 0;
  height: 8px;
  border-radius: 4px;
}
.safe {
  background: #4fae5f;
}
.warn {
  background: #e5b93c;
}
.bad {
  background: #d9534c;
}
.bar i {
  position: absolute;
  top: -4px;
  width: 16px;
  height: 16px;
  margin-left: -8px;
  border: 3px solid var(--surface);
  border-radius: 50%;
  background: var(--text);
  box-shadow: 0 0 0 1px var(--line-strong);
}
.names {
  display: flex;
  gap: 4px;
  margin: 0 8px 4px;
}
.names small {
  flex-basis: 0;
  color: var(--muted);
  text-align: center;
  white-space: nowrap;
}
</style>
