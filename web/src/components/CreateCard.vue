<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { ApiError, newKey, request } from '@/api/client'
import type { Product } from '@/api/types'
import { cents, errorText } from '@/format'
import { user } from '@/session'

const props = defineProps<{ product: Product; fee: string }>()
const emit = defineEmits<{ close: []; created: [] }>()
const dialog = ref<HTMLDialogElement>()
const amount = ref(props.product.min)
const quantity = ref(1)
const note = ref('')
const busy = ref(false)
const failure = ref('')
// 同一次提交重试时沿用同一个编号，后端据此去重；改了内容才换新的
let key = ''
let submitted = ''

// 仅用于显示预计金额，实际扣款由后端计算
const total = computed(() => ((cents(amount.value) + cents(props.fee)) * quantity.value) / 100)
const short = computed(() => cents(user.value?.available ?? '0') < Math.round(total.value * 100))

async function submit() {
  busy.value = true
  failure.value = ''
  const form = { product: props.product.code, amount: amount.value, quantity: quantity.value, note: note.value }
  const content = JSON.stringify(form)
  if (content !== submitted) {
    key = newKey()
    submitted = content
  }
  try {
    await request('/cards', { method: 'POST', body: JSON.stringify({ ...form, key }) })
    emit('created')
  } catch (e) {
    failure.value = e instanceof ApiError ? errorText(e) : '网络异常，再点一次即可，不会重复扣款'
  } finally {
    busy.value = false
  }
}

onMounted(() => dialog.value?.showModal())
</script>

<template>
  <dialog ref="dialog" aria-labelledby="create-title" @close="emit('close')">
    <header><h2 id="create-title">开通新卡</h2><button type="button" class="icon-btn" aria-label="关闭" @click="dialog?.close()"><X :size="18" /></button></header>
    <form @submit.prevent="submit">
      <p class="picked"><strong>BIN {{ product.bin }}</strong><span class="muted">{{ product.network }} · {{ product.area }}{{ product.remaining === null ? '' : ` · 余 ${product.remaining} 张` }}</span></p>
      <div class="two">
        <label>每张首充（最低 {{ product.min }} USDT）<input v-model="amount" class="field" inputmode="decimal" pattern="\d{1,6}(\.\d{1,2})?" title="最多两位小数" required /></label>
        <label>开卡数量<input v-model.number="quantity" class="field" type="number" min="1" max="20" required /></label>
      </div>
      <label>备注（可选）<input v-model="note" class="field" maxlength="100" placeholder="例如：项目名称或用途" /></label>
      <dl>
        <div><dt class="muted">首充金额</dt><dd>{{ amount || '0' }} × {{ quantity }}</dd></div>
        <div><dt class="muted">开卡费</dt><dd>{{ fee }} × {{ quantity }}</dd></div>
        <div class="sum"><dt>预计扣款</dt><dd>{{ total.toFixed(2) }} USDT</dd></div>
      </dl>
      <p v-if="failure" class="error-text" role="alert">{{ failure }}</p>
      <footer>
        <span class="muted">账户可用 {{ user?.available }} USDT</span>
        <RouterLink v-if="short" to="/app/wallet?tab=deposit" class="primary">余额不足，去充值</RouterLink>
        <button v-else class="primary" :disabled="busy">{{ busy ? '提交中…' : '确认开卡' }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
dialog {
  width: min(480px, 100vw);
  max-width: none;
  height: 100dvh;
  max-height: none;
  margin: 0 0 0 auto;
  padding: 24px;
  background: var(--surface);
  color: var(--text);
  border: 0;
  border-left: 1px solid var(--line);
}
dialog::backdrop {
  background: rgb(0 0 0 / 55%);
}
header,
footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
form {
  display: grid;
  gap: 18px;
  margin-top: 20px;
}
label {
  display: grid;
  gap: 6px;
}
.field {
  width: 100%;
}
.two {
  display: grid;
  grid-template-columns: 2fr 1fr;
  align-items: end;
  gap: 14px;
}
dl div {
  display: flex;
  justify-content: space-between;
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.picked {
  display: grid;
  padding: 14px 16px;
  background: var(--hero);
  border: 1px solid var(--line-strong);
  border-radius: 14px;
}
.picked strong {
  font-size: 20px;
}
.sum {
  font-size: 18px;
  font-weight: 600;
}
</style>
