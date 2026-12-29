<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeftRight, Bell, CodeXml, CreditCard, Ellipsis, LayoutGrid, LogOut, Send, Settings, ShieldCheck, Sparkles, Users, Wallet,
} from '@lucide/vue'
import BrandMark from '@/components/BrandMark.vue'
import ThemeButton from '@/components/ThemeButton.vue'
import { brand } from '@/config/brand'
import { dateTime } from '@/format'
import { loadNews, markNewsRead, news, unread } from '@/news'
import { refreshUser, signOut, user } from '@/session'

const nav = [
  { to: '/app/dashboard', label: '资产总览', short: '首页', icon: LayoutGrid },
  { to: '/app/wallet', label: '我的钱包', short: '钱包', icon: Wallet },
  { to: '/app/cards', label: '虚拟卡包', short: '卡包', icon: CreditCard },
  { to: '/app/auto-pay', label: '订阅充值协议', icon: Sparkles },
  { to: '/app/transactions', label: '消费交易', short: '交易', icon: ArrowLeftRight },
  { to: '/app/rebate', label: '邀请返佣', icon: Users },
  { to: '/app/developer', label: '开发者 API', icon: CodeXml },
  { to: '/app/risk', label: '安全风控', icon: ShieldCheck },
]
// 手机底栏放常用的四个，其余收进「更多」
const main = nav.filter((n) => n.short)
const rest = [...nav.filter((n) => !n.short), { to: '/app/settings', label: '账户设置', icon: Settings }]

const route = useRoute()
const router = useRouter()
const open = ref<'' | 'more' | 'news'>('')
const toggle = (name: 'more' | 'news') => (open.value = open.value === name ? '' : name)
// 子页面（如开卡页）也算在所属栏目里
const active = (to: string) => route.path === to || route.path.startsWith(`${to}/`)
const restActive = computed(() => rest.some((n) => active(n.to)))
const contact = brand.telegramGroup || brand.telegramChannel
const error = ref('')

onMounted(loadNews)
function toggleNews() {
  toggle('news')
  if (open.value === 'news') markNewsRead()
}
watch(() => route.fullPath, () => (open.value = ''))
watch(() => route.path, () => {
  refreshUser().catch(() => {}) // 余额刷新失败时沿用旧值
})

async function leave() {
  error.value = ''
  try {
    await signOut()
    await router.push('/login')
  } catch {
    error.value = '退出失败，请重试'
  }
}
</script>

<template>
  <div class="shell" @keydown.esc="open = ''">
    <aside>
      <RouterLink to="/app/dashboard" class="brand"><BrandMark /></RouterLink>
      <nav aria-label="主导航">
        <RouterLink v-for="n in nav" :key="n.to" :to="n.to" :class="{ on: active(n.to) }"><component :is="n.icon" :size="17" />{{ n.label }}</RouterLink>
      </nav>
      <p v-if="error" class="error-text" role="alert">{{ error }}</p>
      <div class="who">
        <span class="avatar" aria-hidden="true">{{ user?.username.slice(0, 1).toUpperCase() }}</span>
        <p><strong>{{ user?.username }}</strong><small class="muted">{{ user?.email }}</small></p>
        <RouterLink to="/app/settings" class="icon-btn" aria-label="账户设置" title="账户设置"><Settings :size="16" /></RouterLink>
        <button type="button" class="icon-btn" aria-label="退出登录" title="退出登录" @click="leave"><LogOut :size="16" /></button>
      </div>
    </aside>

    <header>
      <RouterLink to="/app/dashboard" class="mobile-brand" aria-label="回到首页"><img :src="brand.logo" alt="" width="34" height="34" /></RouterLink>
      <strong class="title">{{ route.meta.title }}</strong>
      <RouterLink to="/app/wallet" class="pill" :aria-label="`可用余额 ${user?.available} USDT`">
        <Wallet :size="15" class="accent" /><span class="muted">可用余额</span><strong>{{ user?.available }}</strong><small class="accent">USDT</small>
      </RouterLink>
      <a v-if="contact" :href="contact" target="_blank" rel="noopener" class="icon-btn" aria-label="Telegram 联系方式" title="Telegram 联系方式"><Send :size="16" /></a>
      <button type="button" class="icon-btn" :aria-label="unread ? `公告，${unread} 条未读` : '公告'" :aria-expanded="open === 'news'" @click="toggleNews">
        <Bell :size="16" /><i v-if="unread">{{ unread }}</i>
      </button>
      <ThemeButton />
      <div v-if="open === 'news'" class="panel news">
        <p v-if="!news.length" class="muted state-row">暂无公告</p>
        <article v-for="n in news" :key="n.id"><strong>{{ n.title }}</strong><p>{{ n.body }}</p><small class="muted">{{ dateTime(n.createdAt) }}</small></article>
      </div>
    </header>

    <main><RouterView /></main>

    <div v-if="open" class="scrim" :class="open" @click="open = ''" />
    <div v-if="open === 'more'" class="panel sheet">
      <p class="sheet-who"><strong>{{ user?.username }}</strong><small class="muted">{{ user?.email }}</small></p>
      <RouterLink v-for="n in rest" :key="n.to" :to="n.to" :class="{ on: active(n.to) }"><component :is="n.icon" :size="18" />{{ n.label }}</RouterLink>
      <button type="button" @click="leave"><LogOut :size="18" />退出登录</button>
      <p v-if="error" class="error-text" role="alert">{{ error }}</p>
    </div>
    <nav class="bottom" aria-label="底部导航">
      <RouterLink v-for="n in main" :key="n.to" :to="n.to" :class="{ on: active(n.to) }"><component :is="n.icon" :size="19" />{{ n.short }}</RouterLink>
      <button type="button" :class="{ on: restActive || open === 'more' }" :aria-expanded="open === 'more'" @click="toggle('more')"><Ellipsis :size="19" />更多</button>
    </nav>
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template: 58px 1fr / 232px minmax(0, 1fr);
  min-height: 100dvh;
}
aside {
  position: sticky;
  top: 0;
  grid-row: 1 / 3;
  display: flex;
  flex-direction: column;
  gap: 24px;
  height: 100dvh;
  padding: 16px 16px 14px;
  overflow-y: auto;
  background: var(--surface);
  border-right: 1px solid var(--line);
}
.brand {
  padding: 0 4px;
}
aside nav {
  display: grid;
  gap: 4px;
  margin-bottom: auto;
}
aside nav a {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 40px;
  padding: 0 12px;
  border: 1px solid transparent;
  border-radius: 12px;
  color: var(--muted);
  font-size: 13px;
}
aside nav a:hover {
  background: var(--raised);
  color: var(--text);
}
aside nav a.on {
  background: var(--on);
  border-color: var(--on-line);
  color: var(--on-text);
  font-weight: 600;
}
aside nav a.on::after {
  content: '';
  width: 6px;
  height: 6px;
  margin-left: auto;
  border-radius: 50%;
  background: var(--button);
}
.who {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 14px;
  border-top: 1px solid var(--line);
}
.who p {
  display: grid;
  flex: 1;
  min-width: 0;
  font-size: 13px;
}
.who p > * {
  overflow: hidden;
  text-overflow: ellipsis;
}
.who .icon-btn {
  flex: none;
  width: 30px;
  height: 30px;
}
.avatar {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 13px;
  font-weight: 600;
}
header {
  position: sticky;
  top: 0;
  z-index: 10;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 var(--page-x);
  background: color-mix(in srgb, var(--bg) 88%, transparent);
  border-bottom: 1px solid var(--line);
  backdrop-filter: blur(12px);
}
.title {
  margin-right: auto;
}
.mobile-brand,
.bottom {
  display: none;
}
.mobile-brand img {
  display: block;
  border-radius: 10px;
}
.pill {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 12px;
  background: var(--surface);
  border: 1px solid var(--line-strong);
  border-radius: 999px;
  font-size: 13px;
  white-space: nowrap;
}
.pill small {
  font-weight: 700;
}
.icon-btn i {
  position: absolute;
  top: -4px;
  right: -4px;
  min-width: 17px;
  padding: 0 4px;
  border-radius: 9px;
  background: #b3312b;
  color: #fff;
  font: 600 12px/17px sans-serif;
}
.news {
  position: absolute;
  top: 52px;
  right: var(--page-x);
  width: min(360px, calc(100vw - 32px));
  max-height: min(480px, 70dvh);
  padding: 8px 16px;
  overflow: auto;
}
.news article {
  padding: 12px 0;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.news article + article {
  border-top: 1px solid var(--line);
}
main {
  width: 100%;
  max-width: 1480px;
  margin: 0 auto;
  padding: 24px var(--page-x) 44px;
}
.scrim {
  position: fixed;
  inset: 0;
  z-index: 9;
}
.sheet {
  display: none;
}
@media (max-width: 960px) {
  .shell {
    grid-template: 60px 1fr / minmax(0, 1fr);
  }
  aside,
  .title,
  .pill > svg,
  .pill > .muted {
    display: none;
  }
  .mobile-brand {
    display: block;
    margin: 0 auto 0 -5px;
    padding: 5px;
  }
  .pill {
    height: 44px;
  }
  main {
    padding-block: 16px calc(104px + env(safe-area-inset-bottom));
  }
  .scrim.more {
    z-index: 11;
    background: rgb(0 0 0 / 45%);
  }
  .bottom {
    position: fixed;
    right: 12px;
    bottom: calc(10px + env(safe-area-inset-bottom));
    left: 12px;
    z-index: 12;
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    padding: 5px;
    background: var(--surface);
    border: 1px solid var(--line-strong);
    border-radius: 26px;
    box-shadow: 0 8px 28px rgb(0 0 0 / 22%);
  }
  .bottom > * {
    display: grid;
    gap: 3px;
    justify-items: center;
    padding: 8px 0;
    border: 1px solid transparent;
    border-radius: 21px;
    color: var(--muted);
    font-size: 12px;
    line-height: 1.3;
  }
  .bottom > .on {
    background: var(--on);
    border-color: var(--on-line);
    color: var(--on-text);
    font-weight: 600;
  }
  .sheet {
    position: fixed;
    right: 12px;
    bottom: calc(92px + env(safe-area-inset-bottom));
    left: 12px;
    z-index: 12;
    display: grid;
    padding: 8px;
  }
  .sheet > * {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 46px;
    padding: 0 12px;
    border-radius: 12px;
  }
  .sheet > .on {
    background: var(--raised);
    font-weight: 600;
  }
  .sheet-who {
    justify-content: space-between;
    overflow-wrap: anywhere;
  }
}
</style>
