<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import QRCode from 'qrcode'
import { Copy } from '@lucide/vue'
import { request } from '@/api/client'
import type { Deposit, ExactOrder } from '@/api/types'
import { dateTime, errorText } from '@/format'

const props = defineProps<{ deposit: Deposit; chain: { id: string; name: string } }>()
const emit = defineEmits<{ reload: [] }>()
const amount = ref('')
const agreed = ref(false)
const busy = ref(false)
const failure = ref('')
const copied = ref('')
const qr = ref('')
const fixedFee = computed(() => props.deposit.exact.find((c) => c.id === props.chain.id)?.fixedFee ?? '0')
const orders = computed(() => props.deposit.orders.filter((o) => o.chain === props.chain.id))
const current = computed(() => orders.value.find((o) => !o.paid && !o.expired))
// 仅用于预览，实际入账由后端计算
const net = computed(() => {
  const v = Number(amount.value) * (1 - Number(props.deposit.feePercent) / 100) - Number(fixedFee.value)
  return v > 0 ? (Math.floor(v * 100 + 1e-6) / 100).toFixed(2) : '0.00'
})
const label = (o: ExactOrder) => (o.paid ? '已入账' : o.expired ? '已过期' : '待付款')

watch(() => current.value?.address, async (a) => (qr.value = a ? await QRCode.toDataURL(a, { width: 184, margin: 2 }) : ''), { immediate: true })
async function create() {
  busy.value = true
  failure.value = ''
  try {
    await request('/deposit/orders', { method: 'POST', body: JSON.stringify({ chain: props.chain.id, amount: amount.value }) })
    amount.value = ''
    agreed.value = false
    emit('reload')
  } catch (e) {
    failure.value = errorText(e)
  } finally {
    busy.value = false
  }
}
async function copy(what: string, text: string) {
  copied.value = await navigator.clipboard.writeText(text).then(() => what, () => '')
  setTimeout(() => (copied.value = ''), 2000)
}
// 有待付款的订单时定时查到账
const timer = setInterval(() => current.value && emit('reload'), 15000)
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div v-if="current" class="pay">
    <img v-if="qr" :src="qr" :alt="`${chain.name} 收款地址二维码`" width="184" height="184" />
    <div>
      <p class="muted">请一次转入这个精确金额，一位都不能差</p>
      <p class="amount">{{ current.payAmount }} <small>USDT</small></p>
      <button type="button" class="primary" @click="copy('amount', current.payAmount)"><Copy :size="15" /> {{ copied === 'amount' ? '已复制' : '复制金额' }}</button>
      <p class="muted">{{ chain.name }} 收款地址</p>
      <code>{{ current.address }}</code>
      <button type="button" class="outline-btn" @click="copy('address', current.address)"><Copy :size="15" /> {{ copied === 'address' ? '已复制' : '复制地址' }}</button>
      <p class="muted">请在 {{ dateTime(current.expiresAt) }} 前付款。交易所提现会扣手续费，请确保实际到账就是上面的金额。到账后自动更新。</p>
    </div>
  </div>
  <form v-else @submit.prevent="create">
    <p class="muted">先创建订单，再按系统给出的精确金额一次转账。</p>
    <label>充值金额（最低 {{ deposit.min }} USDT）<input v-model="amount" class="field" inputmode="decimal" pattern="\d{1,6}(\.\d{1,2})?" title="最多两位小数" required /></label>
    <p>预计到账 <strong>{{ net }} USDT</strong> <span class="muted">（扣 {{ deposit.feePercent }}%{{ Number(fixedFee) ? ` 和固定费用 ${fixedFee} USDT` : '' }}）</span></p>
    <label class="check"><input v-model="agreed" type="checkbox" required />我知道转账金额必须和订单完全一致，否则不会自动到账</label>
    <p v-if="failure" class="error-text" role="alert">{{ failure }}</p>
    <button class="primary" :disabled="busy">{{ busy ? '创建中…' : '创建充值订单' }}</button>
  </form>
  <ul v-if="orders.length">
    <li v-for="o in orders" :key="o.id"><span>{{ dateTime(o.createdAt) }}</span><span>{{ o.payAmount }} USDT</span><span class="tag" :class="{ idle: !o.paid && o.expired, wait: !o.paid && !o.expired }">{{ label(o) }}</span></li>
  </ul>
</template>

<style scoped>
.pay {
  display: flex;
  flex-wrap: wrap;
  gap: 20px;
}
.pay img {
  border-radius: 14px;
}
.pay > div {
  display: grid;
  flex: 1 1 260px;
  gap: 10px;
  justify-items: start;
}
.amount {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.2;
}
small {
  font-size: 14px;
}
code {
  overflow-wrap: anywhere;
}
form {
  display: grid;
  gap: 14px;
  justify-items: start;
}
label {
  display: grid;
  gap: 6px;
}
.check {
  display: flex;
  align-items: center;
}
li {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
</style>
