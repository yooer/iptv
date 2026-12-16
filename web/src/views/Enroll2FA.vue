<template>
  <!-- 系统要求管理员开启两步验证、而当前管理员还没有开启：登录后只显示这个设置页（后端也只放行设置相关接口） -->
  <AuthShell :title="$t('tfa.force_title')" :subtitle="$t('tfa.force_sub')">
    <TwoFactorEnroll @done="done" />
    <p class="au-note"><button type="button" class="au-link" @click="logout">{{ $t('top.logout') }}</button></p>
  </AuthShell>
</template>

<script setup>
import { useRouter } from 'vue-router'
import AuthShell from './AuthShell.vue'
import TwoFactorEnroll from './TwoFactorEnroll.vue'
import { post } from '../api'
import { session, setSession } from '../session'

const router = useRouter()
function done() {
  session.enroll2fa = false
  router.replace('/dashboard')
}
async function logout() {
  try { await post('/auth/logout') } catch { /* 会话可能已失效 */ }
  setSession(null)
  router.replace('/login')
}
</script>
