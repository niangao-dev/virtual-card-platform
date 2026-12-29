<script setup lang="ts">
import type { CardOp, CardRow } from '@/api/types'

defineProps<{ card: CardRow; busy: boolean; inProgress: boolean; revealed: boolean }>()
const emit = defineEmits<{ reveal: []; freeze: []; operate: [kind: CardOp['kind']] }>()
</script>

<template>
  <span v-if="card.status === 'deleted'" class="muted">—</span>
  <span v-else-if="!card.managed" class="muted">未关联渠道</span>
  <span v-else class="actions">
    <button type="button" class="link" :disabled="busy" @click="emit('reveal')">{{ revealed ? '隐藏卡密' : '查看卡密' }}</button>
    <template v-if="card.status === 'active'">
      <button type="button" :disabled="inProgress" @click="emit('operate', 'topup')">充值</button>
      <button type="button" :disabled="inProgress" @click="emit('operate', 'refund')">退款</button>
    </template>
    <button type="button" :disabled="busy || inProgress" @click="emit('freeze')">{{ card.status === 'active' ? '冻结' : '解冻' }}</button>
    <button type="button" class="error-text" :disabled="inProgress" @click="emit('operate', 'delete')">销卡</button>
  </span>
</template>

<style scoped>
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
}
button {
  min-height: 32px;
  font-size: 13px;
}
button:hover:not(:disabled) {
  text-decoration: underline;
}
@media (max-width: 960px) {
  button {
    min-width: 32px;
    min-height: 44px;
  }
}
</style>
