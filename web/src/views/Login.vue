<template>
  <AuthShell :title="ticket ? $t('auth.otp_title') : ''" :subtitle="ticket ? (recovery ? $t('auth.otp_recovery_hint') : $t('auth.otp_hint')) : ''">
    <!-- 第一步：用户名和密码；按钮一直可点，提交时检查没填的项（不置灰，避免让人以为页面卡住） -->
    <form v-if="!ticket" class="au-form" novalidate @submit.prevent="submit">
      <div class="au-fld">
        <label class="au-l" for="au-user">{{ $t('auth.username') }}</label>
        <input id="au-user" ref="userEl" v-model.trim="f.username" class="inp" :class="{ err: miss === 'user' }" autocomplete="username" spellcheck="false" autocapitalize="off" autofocus
          @input="miss === 'user' && (miss = '', error = '')" />
      </div>
      <div class="au-fld">
        <label class="au-l" for="au-pw">{{ $t('auth.password') }}</label>
        <PasswordInput id="au-pw" v-model="f.password" :class="{ err: miss === 'pw' }" @input="miss === 'pw' && (miss = '', error = '')" />
      </div>
      <label class="au-remember"><input v-model="remember" type="checkbox" class="chk" />{{ $t('auth.remember') }}</label>
      <div class="au-err" role="alert">{{ error }}</div>
      <button class="btn pri block" :class="{ busy }" :disabled="busy">{{ busy ? $t('auth.logging_in') : $t('auth.login') }}</button>
    </form>
    <!-- 第二步（账号开启了两步验证）：验证器 App 的 6 位动态码，或恢复码 -->
    <form v-else class="au-form" novalidate @submit.prevent="verify">
      <div class="au-fld">
        <label class="au-l" for="au-otp">{{ recovery ? $t('auth.recovery_code') : $t('auth.otp_code') }}</label>
        <input id="au-otp" ref="otpEl" :value="code" class="inp mono au-otp" :inputmode="recovery ? 'text' : 'numeric'" autocomplete="one-time-code"
          :maxlength="recovery ? 11 : 6" :placeholder="recovery ? 'xxxxx-xxxxx' : '000000'" spellcheck="false" autocapitalize="off" @input="onCode" />
      </div>
      <div class="au-err" role="alert">{{ error }}</div>
      <button class="btn pri block" :class="{ busy }" :disabled="busy || !codeOk">{{ busy ? $t('auth.verifying') : $t('auth.verify') }}</button>
      <div class="au-links">
        <button type="button" class="au-link" @click="toggleRecovery">{{ recovery ? $t('auth.use_otp') : $t('auth.use_recovery') }}</button>
        <button type="button" class="au-link" @click="back()">{{ $t('auth.back_login') }}</button>
      </div>
    </form>
    <p v-if="ticket" class="au-note">{{ $t('auth.otp_lost') }}</p>
    <p v-else class="au-note"><router-link to="/reset" class="au-link">{{ $t('auth.forgot_link') }}</router-link></p>
  </AuthShell>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AuthShell from './AuthShell.vue'
import PasswordInput from './PasswordInput.vue'
import { post } from '../api'
import { session, setSession } from '../session'
import { errText, t } from '../i18n'

const router = useRouter()
const route = useRoute()
// 记住我：记住用户名（下次自动填好），并让登录状态在关闭浏览器后保留（最长 12 小时）；不勾选时关闭浏览器即退出
const REMEMBER_KEY = 'zq.login.user'
const remembered = (() => { try { return localStorage.getItem(REMEMBER_KEY) || '' } catch { return '' } })()
const f = reactive({ username: remembered, password: '' })
const remember = ref(!!remembered)
const miss = ref('') // 没填的项：user / pw（标红）
const userEl = ref(null)
const error = ref('')
const busy = ref(false)
// 第二步：ticket 是第一步返回的令牌（5 分钟内有效），recovery 表示改用恢复码
const ticket = ref('')
const code = ref('')
const recovery = ref(false)
const otpEl = ref(null)
let timer = 0

const codeOk = computed(() => (recovery.value ? code.value.replace(/[\s-]/g, '').length === 10 : /^\d{6}$/.test(code.value)))

function enter(sv) {
  setSession(sv)
  if (session.enroll2fa) { router.replace('/2fa'); return }
  const to = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : '/dashboard'
  router.replace(to)
}

function keepUser() {
  try {
    if (remember.value) localStorage.setItem(REMEMBER_KEY, f.username)
    else localStorage.removeItem(REMEMBER_KEY)
  } catch { /* 隐私模式下不记 */ }
}

async function submit() {
  error.value = ''
  miss.value = ''
  if (!f.username) { miss.value = 'user'; error.value = t('auth.need_username'); userEl.value?.focus(); return }
  if (!f.password) { miss.value = 'pw'; error.value = t('auth.need_password'); document.getElementById('au-pw')?.focus(); return }
  busy.value = true
  keepUser()
  try {
    const r = await post('/auth/login', { username: f.username, password: f.password, remember: remember.value })
    f.password = ''
    if (r.two_factor) {
      ticket.value = r.ticket
      code.value = ''
      recovery.value = false
      clearTimeout(timer)
      timer = setTimeout(() => back(t('errors.auth.otp_expired')), (r.expires_in || 300) * 1000)
      nextTick(() => otpEl.value?.focus())
      return
    }
    enter(r)
  } catch (e) {
    error.value = errText(e)
    f.password = ''
  } finally { busy.value = false }
}

// 动态码只留数字，输满 6 位自动提交
function onCode(e) {
  code.value = recovery.value ? e.target.value.slice(0, 11) : e.target.value.replace(/\D/g, '').slice(0, 6)
  e.target.value = code.value
  if (!recovery.value && code.value.length === 6 && !busy.value) verify()
}

async function verify() {
  if (!codeOk.value || busy.value) return
  error.value = ''
  busy.value = true
  try {
    const sv = await post('/auth/login/verify', { ticket: ticket.value, code: code.value, remember: remember.value })
    clearTimeout(timer)
    ticket.value = ''
    enter(sv)
  } catch (e) {
    code.value = ''
    // 令牌失效（超时、次数用完、账号锁定）：回到第一步
    if (['auth.otp_expired', 'auth.locked', 'auth.disabled', 'auth.ip_not_allowed'].includes(e.code)) { back(errText(e)); return }
    error.value = errText(e) + (e.params?.left ? ' ' + t('auth.otp_left', { n: e.params.left }) : '')
    nextTick(() => otpEl.value?.focus())
  } finally { busy.value = false }
}

function toggleRecovery() {
  recovery.value = !recovery.value
  code.value = ''
  error.value = ''
  nextTick(() => otpEl.value?.focus())
}
function back(msg = '') {
  clearTimeout(timer)
  ticket.value = ''
  code.value = ''
  recovery.value = false
  error.value = msg
}
onBeforeUnmount(() => clearTimeout(timer))
</script>
