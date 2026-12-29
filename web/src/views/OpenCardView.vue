<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight, RefreshCw, Search } from '@lucide/vue'
import type { Product } from '@/api/types'
import CreateCard from '@/components/CreateCard.vue'
import { useLoad } from '@/load'
import { refreshUser, user } from '@/session'

const router = useRouter()
const { data, error, load } = useLoad<{ list: Product[]; fee: string }>(() => '/products')
const search = ref('')
const network = ref('')
const picked = ref<Product | null>(null)
const networks = computed(() => [...new Set(data.value?.list.map((p) => p.network))])
const shown = computed(() => data.value?.list.filter((p) =>
  (!network.value || p.network === network.value) && `${p.bin} ${p.code} ${p.network} ${p.area}`.toLowerCase().includes(search.value.trim().toLowerCase())) ?? [])

async function created() {
  refreshUser().catch(() => {})
  await router.push('/app/cards')
}
onMounted(load)
</script>

<template>
  <div class="page-head">
    <RouterLink to="/app/cards" class="outline-btn"><ArrowLeft :size="15" />返回卡包</RouterLink>
    <p class="muted">可用余额 <strong>{{ user?.available }} USDT</strong> <RouterLink to="/app/wallet?tab=deposit" class="link">去充值</RouterLink></p>
  </div>
  <div class="page-head">
    <div><h1>开通新卡</h1><p class="muted">先选卡段，再填写首充金额和数量。</p></div>
    <button type="button" class="outline-btn" @click="load"><RefreshCw :size="14" />刷新</button>
  </div>
  <CreateCard v-if="picked && data" :product="picked" :fee="data.fee" @close="picked = null" @created="created" />
  <p v-if="error" class="panel state-row error-text" role="alert">{{ error }}</p>
  <p v-else-if="!data" class="panel state-row muted">加载中…</p>
  <p v-else-if="!data.list.length" class="panel state-row muted">暂时没有可开的卡</p>
  <div v-else class="stack">
    <div class="filters">
      <label class="search"><Search :size="16" /><input v-model="search" class="field" type="search" aria-label="搜索卡段" placeholder="BIN、卡组织或地区" /></label>
      <div v-if="networks.length > 1" class="chips" role="group" aria-label="卡组织">
        <button v-for="n in ['', ...networks]" :key="n" type="button" class="chip" :aria-pressed="network === n" @click="network = n">{{ n || '全部' }}</button>
      </div>
    </div>
    <p v-if="!shown.length" class="panel state-row muted">没有符合条件的卡段</p>
    <div class="grid">
      <article v-for="p in shown" :key="p.code" class="panel pad">
        <p><strong>{{ p.network }} · {{ p.area }}</strong> <small v-if="p.remaining !== null" class="muted">剩余 {{ p.remaining }} 张</small></p>
        <h2>BIN {{ p.bin }}</h2>
        <dl>
          <div><dt>开卡费</dt><dd class="accent">{{ data.fee }} USDT</dd></div>
          <div><dt>最低首充</dt><dd>{{ p.min }} USDT</dd></div>
        </dl>
        <button type="button" class="primary" :disabled="p.remaining === 0" @click="picked = p">{{ p.remaining === 0 ? '已售罄' : '选择开卡' }}<ArrowRight v-if="p.remaining !== 0" :size="15" /></button>
      </article>
    </div>
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}
.search {
  flex: 1 1 260px;
  max-width: 420px;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(280px, 100%), 1fr));
  gap: 20px;
}
article {
  display: grid;
  gap: 14px;
}
article p {
  display: flex;
  justify-content: space-between;
  gap: 8px;
}
h2 {
  font-size: 22px;
}
dl {
  display: flex;
  gap: 28px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--line);
}
dt {
  color: var(--muted);
  font-size: 12px;
}
dd {
  font-size: 16px;
  font-weight: 700;
}
</style>
