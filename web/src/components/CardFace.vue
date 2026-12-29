<script setup lang="ts">
import BrandMark from '@/components/BrandMark.vue'
import { cardStatuses } from '@/format'

defineProps<{ last4: string; status: string; holder?: string; network?: string; balance?: string }>()
</script>

<template>
  <div class="face" :class="{ off: status !== 'active' }">
    <div>
      <BrandMark />
      <p class="right"><strong v-if="balance">{{ balance }} USDT</strong><small><i />{{ cardStatuses[status] ?? status }}</small></p>
    </div>
    <div>
      <p><small v-if="holder">{{ holder }}</small><code>•••• {{ last4 }}</code></p>
      <strong v-if="network" class="network">{{ network }}</strong>
    </div>
  </div>
</template>

<style scoped>
.face {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  aspect-ratio: 1.586;
  padding: 7%;
  background: var(--hero);
  border: 1px solid var(--line-strong);
  border-radius: 18px;
  box-shadow: var(--shadow);
}
.face > div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}
.face > div:last-child {
  align-items: flex-end;
}
p {
  display: grid;
  gap: 4px;
}
.right {
  justify-items: end;
}
.right strong {
  font-size: 16px;
}
i {
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 6px;
  border-radius: 50%;
  background: var(--button);
  vertical-align: 2px;
}
.off i {
  background: var(--warn);
}
code {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 1px;
}
.network {
  text-transform: uppercase;
}
</style>
