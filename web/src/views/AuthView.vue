<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, Eye, EyeOff } from '@lucide/vue'
import { ApiError } from '@/api/client'
import BrandMark from '@/components/BrandMark.vue'
import ThemeButton from '@/components/ThemeButton.vue'
import { signIn } from '@/session'

const route = useRoute()
const router = useRouter()
const registering = computed(() => route.path.startsWith('/register'))
const form = reactive({ email: '', username: '', password: '', invite: String(route.params.invite ?? '') })
const visible = ref(false)
const busy = ref(false)
const error = ref('')
watch(registering, () => (error.value = ''))

async function submit() {
  busy.value = true
  error.value = ''
  try {
    const { email, password } = form
    await (registering.value ? signIn('/auth/register', { ...form }) : signIn('/auth/login', { email, password }))
    const to = route.query.redirect
    // 只接受站内路径，防止被带去别的网站
    await router.push(typeof to === 'string' && to.startsWith('/app/') ? to : '/app/dashboard')
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '网络异常，请稍后重试'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="page">
    <aside>
      <BrandMark />
      <div class="pitch">
        <h2>一个工作台，<br />管理所有虚拟卡</h2>
        <p class="muted">查看余额、卡片和交易，资金变动逐笔可查。</p>
        <div class="card" aria-hidden="true"><BrandMark /><span>•••• •••• •••• ••••</span><small>VIRTUAL</small></div>
      </div>
    </aside>
    <main>
      <div class="tools"><ThemeButton /></div>
      <section class="panel box">
        <nav aria-label="账户表单">
          <RouterLink :to="{ path: '/login', query: route.query }" :class="{ on: !registering }">登录</RouterLink>
          <RouterLink :to="{ path: '/register', query: route.query }" :class="{ on: registering }">注册</RouterLink>
        </nav>
        <h1>{{ registering ? '创建账户' : '登录你的账户' }}</h1>
        <form @submit.prevent="submit">
          <label>邮箱<input v-model="form.email" type="email" autocomplete="email" placeholder="name@example.com" required /></label>
          <label v-if="registering">用户名<input v-model="form.username" autocomplete="nickname" maxlength="32" required /></label>
          <label>
            密码
            <span class="password">
              <input
                v-model="form.password"
                :type="visible ? 'text' : 'password'"
                :autocomplete="registering ? 'new-password' : 'current-password'"
                :minlength="registering ? 8 : undefined"
                maxlength="72"
                :placeholder="registering ? '至少 8 位' : '输入密码'"
                required
              />
              <button type="button" :aria-label="visible ? '隐藏密码' : '显示密码'" @click="visible = !visible">
                <component :is="visible ? Eye : EyeOff" :size="17" />
              </button>
            </span>
          </label>
          <label v-if="registering">邀请码（可选）<input v-model="form.invite" autocomplete="off" /></label>
          <p v-if="error" class="error" role="alert">{{ error }}</p>
          <button class="primary submit" :disabled="busy">
            {{ busy ? '请稍候…' : registering ? '注册' : '登录' }}<ArrowRight v-if="!busy" :size="18" />
          </button>
        </form>
      </section>
    </main>
  </div>
</template>

<style scoped>
.page {
  display: grid;
  grid-template-columns: 5fr 7fr;
  min-height: 100vh;
}
aside {
  display: flex;
  flex-direction: column;
  padding: 44px 48px;
  background: var(--surface);
  border-right: 1px solid var(--line);
}
.pitch {
  max-width: 380px;
  margin: auto;
}
h2 {
  font-size: 30px;
  line-height: 1.3;
  margin-bottom: 16px;
}
.card {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  aspect-ratio: 1.586;
  max-width: 320px;
  margin-top: 32px;
  padding: 24px;
  border-radius: 16px;
  background: var(--hero);
  border: 1px solid var(--line-strong);
  box-shadow: var(--shadow);
  transform: rotate(-3deg);
}
main {
  position: relative;
  display: grid;
  place-items: center;
  padding: 72px 20px;
}
.tools {
  position: absolute;
  top: 20px;
  right: 24px;
}
.box {
  width: 100%;
  max-width: 440px;
  padding: 32px;
  border-radius: 20px;
}
nav {
  display: grid;
  grid-template-columns: 1fr 1fr;
  padding: 4px;
  background: var(--soft-button);
  border-radius: 99px;
  text-align: center;
}
nav a {
  padding: 12px 8px;
  border-radius: 99px;
  color: var(--muted);
  font-weight: 600;
}
nav a.on {
  background: var(--on);
  color: var(--on-text);
  box-shadow: inset 0 0 0 1px var(--on-line);
}
h1 {
  margin: 24px 0 16px;
  font-size: 22px;
}
form {
  display: grid;
  gap: 16px;
}
label {
  display: grid;
  gap: 6px;
  font-weight: 600;
}
input {
  width: 100%;
  height: 44px;
  padding: 0 14px;
  background: var(--bg);
  border: 1px solid var(--line-strong);
  border-radius: 12px;
  font-weight: 400;
}
.password {
  position: relative;
}
.password button {
  position: absolute;
  right: 0;
  height: 44px;
  padding: 0 14px;
  color: var(--muted);
}
.submit {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 46px;
  border-radius: 99px;
}
.error {
  color: var(--danger);
}
@media (max-width: 860px) {
  .page {
    grid-template: auto 1fr / minmax(0, 1fr);
  }
  aside {
    padding: 20px;
    border: 0;
  }
  .pitch {
    display: none;
  }
  main {
    place-items: start center;
    padding-top: 32px;
  }
  .tools {
    top: -58px;
    right: 12px;
  }
}
</style>
