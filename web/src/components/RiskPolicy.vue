<script setup lang="ts">
import type { Risk } from '@/api/types'

defineProps<{ risk: Risk }>()
</script>

<template>
  <section class="panel pad">
    <header class="block-head">
      <h2>账户保护规则</h2>
      <span class="tag" :class="{ idle: !risk.enforced }">{{ risk.enforced ? '执行中' : '试运行，不自动处置' }}</span>
    </header>
    <div v-for="g in [{ name: '消费失败率', tiers: risk.failureTiers }, { name: '退款率', tiers: risk.refundTiers }]" :key="g.name" class="group">
      <h3>{{ g.name }}</h3>
      <dl>
        <div v-for="t in g.tiers" :key="t.name"><dt class="muted">{{ t.name }}</dt><dd>≥ {{ t.percent }}%</dd><small class="muted">{{ t.effect }}</small></div>
      </dl>
    </div>
    <p class="muted">满 {{ risk.minSamples }} 笔交易后开始计算。命中多个档位时，仅执行最高档，立即生效。封号没收的可用余额，解封后返还。</p>
  </section>
</template>

<style scoped>
.group {
  margin-bottom: 18px;
}
h3 {
  margin: 0 0 10px;
  font-size: 14px;
}
dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 12px;
}
dl div {
  padding: 14px 16px;
  background: var(--raised);
  border: 1px solid var(--line);
  border-radius: 14px;
}
dd {
  margin: 4px 0;
  font-size: 18px;
  font-weight: 700;
}
</style>
