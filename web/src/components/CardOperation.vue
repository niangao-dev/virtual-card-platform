<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { ApiError, newKey, request } from '@/api/client'
import type { CardRow } from '@/api/types'
import { errorText } from '@/format'
import { user } from '@/session'

const props = defineProps<{ card: CardRow; kind: 'topup' | 'refund' | 'delete'; feePercent: number }>()
const emit = defineEmits<{ close: []; done: [] }>()
const dialog = ref<HTMLDialogElement>()
const amount = ref('')
const agreed = ref(false)
const busy = ref(false)
const failure = ref('')
// 重试同一笔时沿用编号，后端据此去重；改了金额才换新的
let key = ''
let submitted: string | null = null

const title = computed(() => ({ topup: '卡片充值', refund: '退款到余额', delete: '销卡' })[props.kind])

async function submit() {
  busy.value = true
  failure.value = ''
  if (amount.value !== submitted) {
    key = newKey()
    submitted = amount.value
  }
  try {
    await request(`/cards/${props.card.id}/ops`, { method: 'POST', body: JSON.stringify({ key, kind: props.kind, amount: amount.value }) })
    emit('done')
  } catch (e) {
    failure.value = e instanceof ApiError ? errorText(e) : '网络异常，再点一次即可，不会重复操作'
  } finally {
    busy.value = false
  }
}
onMounted(() => dialog.value?.showModal())
</script>

<template>
  <dialog ref="dialog" aria-labelledby="op-title" @close="emit('close')">
    <header><h2 id="op-title">{{ title }}</h2><button type="button" class="icon-btn" aria-label="关闭" @click="dialog?.close()"><X :size="18" /></button></header>
    <form @submit.prevent="submit">
      <p><code>{{ card.bin }}******{{ card.last4 }}</code> <span class="muted">卡内余额 {{ card.balance }} USDT</span></p>
      <template v-if="kind !== 'delete'">
        <label>{{ kind === 'topup' ? '充值金额' : '退款金额' }}（USDT）<input v-model="amount" class="field" inputmode="decimal" pattern="\d{1,6}(\.\d{1,2})?" title="最多两位小数" autofocus required /></label>
        <p v-if="kind === 'topup'" class="muted">从账户余额扣款，可用 {{ user?.available }} USDT。</p>
        <p v-else class="muted">从卡内退回账户余额，卡内需要留最低余额，到账金额以渠道实际退回为准。</p>
      </template>
      <template v-else>
        <p>销卡后<strong>不能恢复</strong>，这张卡绑定的订阅和自动扣款都会失败。</p>
        <p class="muted">卡内剩余的钱会退回账户余额，金额以渠道实际退回为准。还有未清算的交易时不能销卡。</p>
        <label class="check"><input v-model="agreed" type="checkbox" required />我确认要注销这张卡</label>
      </template>
      <p v-if="kind !== 'topup' && feePercent">您的退款率偏高，退回的金额会加收 {{ feePercent }}%。</p>
      <p v-if="failure" class="error-text" role="alert">{{ failure }}</p>
      <footer>
        <button type="button" class="outline-btn" @click="dialog?.close()">取消</button>
        <button class="primary" :class="{ danger: kind === 'delete' }" :disabled="busy">{{ busy ? '提交中…' : `确认${title}` }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
dialog {
  width: min(460px, calc(100vw - 32px));
  padding: 22px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: 20px;
}
dialog::backdrop {
  background: rgb(0 0 0 / 55%);
}
header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
form {
  display: grid;
  gap: 16px;
  margin-top: 16px;
}
label {
  display: grid;
  gap: 6px;
}
.field {
  width: 100%;
}
.check {
  display: flex;
  align-items: center;
}
footer {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
.danger {
  background: #b3382f;
  color: #fff;
}
</style>
