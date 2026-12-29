<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import QRCode from 'qrcode'
import { ArrowDownToLine, ArrowUpRight, Copy, Eye, EyeOff, Plus, ReceiptText } from '@lucide/vue'
import type { Dashboard, Deposit, LedgerRow, Page } from '@/api/types'
import ExactDeposit from '@/components/ExactDeposit.vue'
import PagerBar from '@/components/PagerBar.vue'
import { dateTime, ledgerKinds, signed } from '@/format'
import { useLoad } from '@/load'
import { refreshUser, user } from '@/session'

const route = useRoute()
const tabs = [['', '余额与流水'], ['deposit', '充值'], ['withdrawal', '提现'], ['deposits', '充值记录']] as const
// 认不出的 tab（包括旧链接 ?tab=ledger）都回到余额与流水
const tab = computed(() => tabs.find(([k]) => k === route.query.tab)?.[0] ?? '')
const link = (k: string) => (k ? `/app/wallet?tab=${k}` : '/app/wallet')
const title = computed(() => (tab.value ? tabs.find(([k]) => k === tab.value)![1] : '账户资金'))
const services = [
  { to: link('deposit'), name: '充值', note: '转入 USDT，确认后自动入账', icon: ArrowDownToLine },
  { to: link('withdrawal'), name: '提现', note: '把余额转到自己的钱包', icon: ArrowUpRight },
  { to: link('deposits'), name: '充值记录', note: '查看每笔链上到账', icon: ReceiptText },
  { to: '/app/cards/open', name: '开通新卡', note: '用余额开卡和首充', icon: Plus },
]
const summary = useLoad<Dashboard>(() => '/dashboard')
const hidden = ref(false)
const money = (v?: string) => (hidden.value ? '••••' : (v ?? '—'))
const deposit = useLoad<Deposit>(() => '/deposit')
const page = ref(1)
const ledger = useLoad<Page<LedgerRow>>(() => `/ledger?page=${page.value}`)
const chainId = ref('')
const chains = computed(() => {
  const d = deposit.data.value
  if (!d) return []
  const own = d.enabled ? d.chains.map((c) => ({ ...c, exact: false, confirm: `${c.confirmations} 次`, fixedFee: '0' })) : []
  return [...own, ...d.exact.map((c) => ({ ...c, exact: true, confirm: c.confirmations ? `${c.confirmations} 次` : '最终确认' }))]
})
const chain = computed(() => chains.value.find((c) => c.id === chainId.value) ?? chains.value[0])
async function reload() {
  await Promise.all([deposit.load(), refreshUser().catch(() => {})])
}
const chainName = (id: string) => ({ bsc: 'BSC', polygon: 'Polygon', tron: 'TRON', solana: 'Solana' })[id] ?? id
const qr = ref('')
const copied = ref('复制地址')

watch(() => deposit.data.value?.address, async (a) => (qr.value = a ? await QRCode.toDataURL(a, { width: 184, margin: 2 }) : ''))
watch(page, ledger.load)
async function copy() {
  copied.value = await navigator.clipboard.writeText(deposit.data.value!.address!).then(() => '已复制', () => '复制失败')
  setTimeout(() => (copied.value = '复制地址'), 2000)
}
onMounted(() => {
  summary.load()
  deposit.load()
  ledger.load()
})
</script>

<template>
  <div class="page-head">
    <h1>{{ title }}</h1>
    <nav class="segment" aria-label="钱包功能"><RouterLink v-for="[k, name] in tabs" :key="k" :to="link(k)" :class="{ on: tab === k }">{{ name }}</RouterLink></nav>
  </div>

  <div v-if="!tab" class="top">
    <section class="panel hero pad">
      <header class="block-head"><h2 class="muted">可用余额</h2><button type="button" class="soft-btn hide" @click="hidden = !hidden"><component :is="hidden ? EyeOff : Eye" :size="15" />{{ hidden ? '显示金额' : '隐藏金额' }}</button></header>
      <div class="balance">
        <div><p><strong>{{ money(user?.available) }}</strong> <span class="muted">USDT</span></p><small class="muted">可用于开卡和卡片充值</small></div>
        <RouterLink :to="link('deposit')" class="primary"><ArrowDownToLine :size="15" />充值</RouterLink>
        <RouterLink :to="link('withdrawal')" class="soft-btn"><ArrowUpRight :size="15" />提现</RouterLink>
      </div>
      <dl class="cells">
        <div><dt>冻结金额</dt><dd>{{ money(summary.data.value?.frozen) }} USDT</dd></div>
        <div><dt>累计充值</dt><dd>{{ money(summary.data.value?.totalDeposit) }} USDT</dd></div>
        <div><dt>卡内余额</dt><dd>{{ money(summary.data.value?.cardBalance) }} USDT</dd></div>
      </dl>
    </section>
    <section class="panel pad">
      <header class="block-head"><h2>快捷服务</h2></header>
      <nav class="services" aria-label="快捷服务">
        <RouterLink v-for="v in services" :key="v.name" :to="v.to"><strong><component :is="v.icon" :size="16" class="accent" />{{ v.name }}</strong><small class="muted">{{ v.note }}</small></RouterLink>
      </nav>
    </section>
  </div>
  <section v-if="!tab" class="panel pad">
    <header class="block-head"><h2>资金收支明细</h2></header>
    <p v-if="ledger.error.value" class="state-row error-text" role="alert">{{ ledger.error.value }}</p>
    <p v-else-if="!ledger.data.value" class="state-row muted">加载中…</p>
    <p v-else-if="!ledger.data.value.total" class="state-row muted">还没有资金记录</p>
    <template v-else>
      <div class="table-wrap">
        <table>
          <thead><tr><th>业务</th><th>业务单号</th><th class="num">可用变化</th><th class="num">冻结变化</th><th class="num">变更后可用</th><th>时间</th></tr></thead>
          <tbody>
            <tr v-for="r in ledger.data.value.list" :key="r.id">
              <td><strong>{{ ledgerKinds[r.kind] ?? r.kind }}</strong></td><td data-label="业务单号"><code>{{ r.refNo }}</code></td>
              <td data-label="可用变化" class="num key"><strong :class="{ accent: Number(r.availableDelta) > 0 }">{{ signed(r.availableDelta) }}</strong></td><td data-label="冻结变化" class="num">{{ Number(r.frozenDelta) ? signed(r.frozenDelta) : '—' }}</td><td data-label="变更后可用" class="num">{{ r.balance }}</td><td data-label="时间">{{ dateTime(r.createdAt) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <PagerBar v-model="page" :total="ledger.data.value.total" />
    </template>
  </section>

  <section v-else-if="tab === 'withdrawal'" class="panel state-row"><p class="muted">提现功能还在开发中。</p></section>

  <p v-else-if="deposit.error.value" class="panel state-row error-text" role="alert">{{ deposit.error.value }}</p>
  <p v-else-if="!deposit.data.value" class="panel state-row muted">加载中…</p>

  <section v-else-if="tab === 'deposits'" class="panel pad">
    <p v-if="!deposit.data.value.deposits.length" class="state-row muted">还没有充值记录。转账确认后会显示在这里。</p>
    <div v-else class="table-wrap">
      <table>
        <thead><tr><th>时间</th><th>网络</th><th>交易哈希</th><th class="num">金额</th><th>状态</th></tr></thead>
        <tbody>
          <tr v-for="d in deposit.data.value.deposits" :key="d.chain + d.txHash">
            <td>{{ dateTime(d.createdAt) }}</td><td data-label="网络">{{ chainName(d.chain) }}</td><td data-label="交易哈希"><code>{{ d.txHash.slice(0, 10) }}…{{ d.txHash.slice(-8) }}</code></td>
            <td data-label="金额" class="num key">{{ d.amount }} USDT</td><td data-label="状态"><span class="tag" :class="{ wait: !d.credited }">{{ d.credited ? '已入账' : '待累计' }}</span></td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <p v-else-if="!chain" class="panel state-row muted">充值通道还没有开放。</p>

  <div v-else class="deposit">
    <section class="panel pad box">
      <h2>充值 USDT</h2>
      <p v-if="!chain.exact" class="muted">专属地址可重复使用，无需创建充值订单。</p>
      <div class="chains" role="group" aria-label="充值网络">
        <button v-for="c in chains" :key="c.id" type="button" :aria-pressed="c.id === chain.id" @click="chainId = c.id"><strong>{{ c.name }}</strong><small class="muted">{{ c.confirm }}{{ c.confirm.endsWith('次') ? '确认' : '' }} · ≥ {{ deposit.data.value.min }} USDT</small></button>
      </div>
      <ExactDeposit v-if="chain.exact" :key="chain.id" :chain="chain" :deposit="deposit.data.value" @reload="reload" />
      <div v-else class="address">
        <img v-if="qr" :src="qr" alt="充值地址二维码" width="184" height="184" />
        <div>
          <p class="muted">{{ chainName(chain.id) }} · USDT 充值地址</p>
          <code>{{ deposit.data.value.address }}</code>
          <button type="button" class="primary" aria-live="polite" @click="copy"><Copy :size="15" /> {{ copied }}</button>
          <p class="muted">二维码仅包含地址，请核对转出网络。</p>
        </div>
      </div>
    </section>
    <aside class="panel hero pad box">
      <h2>到账规则</h2>
      <dl>
        <div><dt class="muted">入账门槛</dt><dd>{{ deposit.data.value.min }} USDT</dd></div>
        <div><dt class="muted">链上确认</dt><dd>{{ chain.confirm }}</dd></div>
        <div><dt class="muted">入金手续费</dt><dd>{{ deposit.data.value.feePercent }}%{{ Number(chain.fixedFee) ? ` + ${chain.fixedFee} USDT` : '' }}</dd></div>
        <div><dt class="muted">USDT 合约</dt><dd><code>{{ chain.contract.slice(0, 8) }}…{{ chain.contract.slice(-6) }}</code></dd></div>
      </dl>
      <p v-if="chain.exact" class="muted">每张订单单独计算，不参与多笔累计。</p>
      <p v-else class="muted">不足门槛可以分多笔转，同一网络累计达到后合并入账。不同网络分别累计。</p>
      <p>只能通过 {{ chain.name }} 转入 USDT。转错网络或币种可能无法找回。</p>
    </aside>
  </div>
</template>

<style scoped>
.top {
  display: grid;
  grid-template-columns: minmax(0, 11fr) minmax(0, 9fr);
  gap: 20px;
  margin-bottom: 20px;
}
.hide {
  font-size: 13px;
}
.balance {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-bottom: 24px;
}
.balance div {
  margin-right: auto;
}
.balance strong {
  font-size: 38px;
  line-height: 1.2;
  overflow-wrap: anywhere;
}
.services {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.services a {
  display: grid;
  gap: 6px;
  padding: 14px;
  background: var(--raised);
  border: 1px solid var(--line);
  border-radius: 14px;
}
.services a:hover {
  border-color: var(--accent-line);
}
.services strong {
  display: flex;
  align-items: center;
  gap: 8px;
}
.deposit {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(260px, 1fr);
  gap: 20px;
}
.box {
  display: grid;
  gap: 14px;
  align-content: start;
}
.chains {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
}
.chains button {
  display: grid;
  gap: 8px;
  align-content: space-between;
  padding: 14px;
  background: var(--raised);
  border: 1px solid var(--line-strong);
  border-radius: 14px;
  text-align: left;
}
.chains button[aria-pressed='true'] {
  background: var(--accent-soft);
  border-color: var(--accent);
}
.address {
  display: flex;
  flex-wrap: wrap;
  gap: 20px;
}
.address img {
  border-radius: 8px;
}
.address div {
  display: grid;
  flex: 1 1 240px;
  gap: 10px;
  align-content: start;
  justify-items: start;
}
.address code {
  font-size: 15px;
  overflow-wrap: anywhere;
}
.box dl div {
  display: flex;
  justify-content: space-between;
  padding: 9px 0;
  border-bottom: 1px solid var(--line);
}
@media (max-width: 1080px) {
  .top,
  .deposit {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 600px) {
  .balance > div {
    flex-basis: 100%;
  }
  .balance > a {
    flex: 1;
  }
  .cells {
    grid-template-columns: 1fr 1fr;
  }
  .cells > div:last-child {
    grid-column: span 2;
  }
}
</style>
