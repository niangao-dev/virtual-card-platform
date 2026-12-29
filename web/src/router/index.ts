import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { brand } from '@/config/brand'
import { loadUser } from '@/session'

const pending = (path: string, title: string): RouteRecordRaw => ({
  path,
  component: () => import('@/views/PendingView.vue'),
  meta: { title },
})

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: () => ({ top: 0 }),
  routes: [
    { path: '/', redirect: '/app/dashboard' },
    { path: '/login', component: () => import('@/views/AuthView.vue'), meta: { title: '登录', guest: true } },
    { path: '/register/:invite?', component: () => import('@/views/AuthView.vue'), meta: { title: '注册', guest: true } },
    {
      path: '/app',
      component: () => import('@/layouts/AppLayout.vue'),
      redirect: '/app/dashboard',
      children: [
        { path: 'dashboard', component: () => import('@/views/DashboardView.vue'), meta: { title: '资产总览' } },
        { path: 'wallet', component: () => import('@/views/WalletView.vue'), meta: { title: '我的钱包' } },
        { path: 'cards', component: () => import('@/views/CardsView.vue'), meta: { title: '虚拟卡包' } },
        { path: 'cards/open', component: () => import('@/views/OpenCardView.vue'), meta: { title: '开通新卡' } },
        { path: 'transactions', component: () => import('@/views/TransactionsView.vue'), meta: { title: '消费交易' } },
        { path: 'risk', component: () => import('@/views/RiskView.vue'), meta: { title: '安全风控' } },
        // 还没做的页面，做好一个替换一个
        pending('auto-pay', '订阅充值协议'),
        pending('rebate', '邀请返佣'),
        pending('settings', '账户设置'),
        pending('developer', '开发者 API'),
        // 合并掉的旧页面
        { path: 'withdrawal', redirect: '/app/wallet?tab=withdrawal' },
        { path: 'global-prices', redirect: '/app/auto-pay' },
        { path: 'api-docs', redirect: '/app/developer' },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/app/dashboard' },
  ],
})

router.beforeEach(async (to) => {
  const signedIn = await loadUser().catch(() => null)
  if (to.meta.guest) return signedIn ? '/app/dashboard' : true
  return signedIn ? true : { path: '/login', query: { redirect: to.fullPath } }
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} · ${brand.name}` : brand.name
})
