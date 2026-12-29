<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ArrowDownToLine, ArrowRight, ArrowUpRight, Eye, EyeOff, Link, Plus, TriangleAlert } from '@lucide/vue'
import type { Dashboard } from '@/api/types'
import CardFace from '@/components/CardFace.vue'
import RecentActivity from '@/components/RecentActivity.vue'
import TrendChart from '@/components/TrendChart.vue'
import { brand } from '@/config/brand'
import { accountStatuses, dateTime } from '@/format'
import { useLoad } from '@/load'
import { news } from '@/news'
import { user } from '@/session'

const { data, error, load } = useLoad<Dashboard>(() => '/dashboard')
const hidden = ref(false)
const copyText = ref('复制邀请链接')
const money = (v: string) => (hidden.value ? '••••' : v)
const contacts = [
  { name: '官方频道', url: brand.telegramChannel },
  { name: 'Telegram 群组', url: brand.telegramGroup },
].filter((c) => c.url)

async function copyInvite() {
  copyText.value = await navigator.clipboard.writeText(`${location.origin}/register/${user.value?.inviteCode}`).then(() => '已复制', () => '复制失败')
  setTimeout(() => (copyText.value = '复制邀请链接'), 2000)
}
onMounted(load)
</script>

<template>
  <div v-if="error" class="panel state-row" role="alert"><p class="error-text">{{ error }}</p><button type="button" class="primary retry" @click="load">重试</button></div>
  <p v-else-if="!data" class="panel state-row muted">加载中…</p>
  <div v-else class="columns">
    <div class="stack">
      <p v-if="user && user.status !== 'active'" class="panel alert" role="alert">
        <TriangleAlert :size="18" /><span>{{ accountStatuses[user.status].text }}</span><RouterLink to="/app/risk" class="link">查看原因<ArrowRight :size="14" /></RouterLink>
      </p>
      <section>
        <h1>可用余额</h1>
        <p class="balance">
          <strong>{{ money(data.available) }}</strong><span class="muted">USDT</span>
          <button type="button" class="icon-btn" :aria-label="hidden ? '显示金额' : '隐藏金额'" @click="hidden = !hidden"><component :is="hidden ? EyeOff : Eye" :size="17" /></button>
        </p>
        <nav class="actions" aria-label="快捷操作">
          <RouterLink to="/app/wallet?tab=deposit" class="primary"><ArrowDownToLine :size="16" />充值</RouterLink>
          <RouterLink to="/app/cards/open" class="soft-btn"><Plus :size="16" />开通新卡</RouterLink>
          <RouterLink to="/app/wallet?tab=withdrawal" class="soft-btn"><ArrowUpRight :size="16" />提现</RouterLink>
        </nav>
        <dl class="cells">
          <div><dt>卡内余额</dt><dd>{{ money(data.cardBalance) }} USDT</dd></div>
          <div><dt>活跃卡片</dt><dd>{{ data.cardsActive }} <small class="muted">/ {{ data.cardsTotal }}</small></dd></div>
          <div><dt>累计消费</dt><dd>{{ money(data.totalSpend) }} USDT</dd></div>
          <div><dt>冻结金额</dt><dd>{{ money(data.frozen) }} USDT</dd></div>
          <div><dt>累计入金</dt><dd>{{ money(data.totalDeposit) }} USDT</dd></div>
        </dl>
      </section>
      <section>
        <header class="block-head">
          <div><h2>我的虚拟卡</h2><small class="muted">最近开通的一张，共 {{ data.cardsTotal }} 张</small></div>
          <RouterLink to="/app/cards" class="link">管理全部<ArrowRight :size="14" /></RouterLink>
        </header>
        <RouterLink v-if="data.latestCard" to="/app/cards" class="card"><CardFace :last4="data.latestCard.last4" :status="data.latestCard.status" :holder="data.latestCard.holder" /></RouterLink>
        <div v-else class="panel state-row"><p class="muted">还没有卡片</p><RouterLink to="/app/cards/open" class="link">去开第一张<ArrowRight :size="14" /></RouterLink></div>
      </section>
      <TrendChart :days="data.trend.slice(-30)" :hidden="hidden" />
    </div>

    <div class="stack">
      <section class="panel pad">
        <header class="block-head"><h2>邀请与联系</h2><small class="muted">已邀请 {{ data.invitedPeople }} 人</small></header>
        <div class="invite">
          <p><small class="muted">我的邀请码</small><code>{{ user?.inviteCode }}</code></p>
          <button type="button" class="primary" aria-live="polite" @click="copyInvite"><Link :size="15" />{{ copyText }}</button>
        </div>
        <ul v-if="contacts.length" class="contacts">
          <li v-for="c in contacts" :key="c.name"><a :href="c.url" target="_blank" rel="noopener"><strong>{{ c.name }}</strong><small class="muted">{{ c.url.replace('https://', '') }}</small></a></li>
        </ul>
      </section>
      <section v-if="news.length" class="panel pad">
        <header class="block-head"><h2>平台公告</h2></header>
        <div class="notices">
          <details v-for="n in news.slice(0, 3)" :key="n.id"><summary><strong>{{ n.title }}</strong><small class="muted">{{ dateTime(n.createdAt) }}</small></summary><p>{{ n.body }}</p></details>
        </div>
      </section>
      <RecentActivity :hidden="hidden" />
    </div>
  </div>
</template>

<style scoped>
h1 {
  color: var(--muted);
  font-size: 15px;
  font-weight: 500;
}
.retry {
  margin-top: 16px;
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 11fr) minmax(0, 9fr);
  gap: 22px;
}
.alert {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  border-color: var(--danger);
  color: var(--danger);
}
.alert .link {
  margin-left: auto;
}
.balance {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.balance strong {
  font-size: 46px;
  line-height: 1.2;
  letter-spacing: -0.02em;
  overflow-wrap: anywhere;
}
.actions {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 136px));
  gap: 8px;
  margin: 12px 0 18px;
}
.actions > * {
  min-height: 42px;
  padding-inline: 8px;
}
/* 上排三格、下排两格 */
.cells {
  grid-template-columns: repeat(6, 1fr);
}
.cells > div {
  grid-column: span 2;
}
.cells > div:nth-child(n + 4) {
  grid-column: span 3;
}
.card {
  display: block;
  max-width: 588px;
  border-radius: 18px;
}
.invite {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px;
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
  border-radius: 14px;
}
.invite p {
  display: grid;
}
.invite code {
  font-size: 19px;
  font-weight: 700;
}
.contacts {
  display: flex;
  gap: 20px;
  margin-top: 16px;
}
.contacts li {
  flex: 1;
}
.contacts a {
  display: grid;
}
.notices {
  display: grid;
  gap: 8px;
}
.notices details {
  background: var(--raised);
  border: 1px solid var(--line);
  border-radius: 12px;
}
.notices summary {
  display: grid;
  padding: 10px 14px;
  cursor: pointer;
  list-style: none;
}
.notices summary::-webkit-details-marker {
  display: none;
}
.notices p {
  padding: 0 14px 12px;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
@media (max-width: 1180px) {
  .columns {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 600px) {
  .actions {
    grid-template-columns: repeat(3, 1fr);
  }
  .actions > * {
    min-height: 44px;
  }
  .cells > div,
  .cells > div:nth-child(n + 4) {
    grid-column: span 3;
  }
  .cells > div:last-child {
    grid-column: span 6;
  }
}
</style>
