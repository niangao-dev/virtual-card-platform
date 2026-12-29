<script setup lang="ts">
export interface Secret { number: string; cvv: string; expire: string; holder: string; address: string }
defineProps<{ secret: Secret; left: number }>()
</script>

<template>
  <dl class="secret">
    <div><dt>卡号</dt><dd><code>{{ secret.number }}</code></dd></div>
    <div><dt>有效期</dt><dd><code>{{ secret.expire }}</code></dd></div>
    <div><dt>CVV</dt><dd><code>{{ secret.cvv }}</code></dd></div>
    <div><dt>持卡人</dt><dd>{{ secret.holder }}</dd></div>
    <div v-if="secret.address"><dt>账单地址</dt><dd>{{ secret.address }}</dd></div>
    <p class="muted">{{ left }} 秒后自动隐藏</p>
  </dl>
</template>

<style scoped>
.secret {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 28px;
  align-items: end;
  padding: 14px 16px;
  background: var(--accent-soft);
  border-radius: 12px;
  white-space: normal;
}
dt {
  color: var(--muted);
  font-size: 12px;
}
dd {
  font-weight: 600;
  overflow-wrap: anywhere;
}
</style>
