<template>
  <AuthShell title="系统安装激活" subtitle="首次进入需输入安装授权 Token，并设置管理员账号与密码">
    <form class="au-form" novalidate @submit.prevent="submit">
      <div class="au-fld">
        <label class="au-l" for="st-tok">安装授权 Token</label>
        <input
          id="st-tok"
          v-model.trim="f.token"
          class="inp mono"
          placeholder="终端运行 iptvctl token 获取"
          autocomplete="off"
          spellcheck="false"
          autofocus
        />
      </div>
      <div class="au-fld">
        <label class="au-l" for="st-user">管理员账号</label>
        <input
          id="st-user"
          v-model.trim="f.username"
          class="inp"
          placeholder="2-32 个字符，如 admin"
          autocomplete="username"
          spellcheck="false"
        />
      </div>
      <div class="au-fld">
        <label class="au-l" for="st-pw">管理员密码</label>
        <PasswordInput id="st-pw" v-model="f.password" placeholder="至少 6 位密码" />
      </div>
      <div class="au-fld">
        <label class="au-l" for="st-pw2">确认密码</label>
        <PasswordInput id="st-pw2" v-model="f.confirm" placeholder="再次输入密码" />
      </div>
      <div v-if="error" class="au-err" role="alert">{{ error }}</div>
      <button class="btn pri block" :class="{ busy }" :disabled="busy">
        {{ busy ? '激活中...' : '激活并进入系统' }}
      </button>
    </form>
  </AuthShell>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import AuthShell from './AuthShell.vue'
import PasswordInput from './PasswordInput.vue'
import { post } from '../api'
import { session, setSession } from '../session'
import { errText } from '../i18n'

const router = useRouter()
const f = reactive({ token: '', username: 'admin', password: '', confirm: '' })
const error = ref('')
const busy = ref(false)

async function submit() {
  error.value = ''
  if (!f.token) { error.value = '请输入安装授权 Token'; return }
  if (!f.username || f.username.length < 2) { error.value = '管理员账号至少 2 个字符'; return }
  if (!f.password || f.password.length < 6) { error.value = '密码至少需要 6 位'; return }
  if (f.password !== f.confirm) { error.value = '两次输入的密码不一致'; return }

  busy.value = true
  try {
    const sv = await post('/auth/setup', {
      token: f.token,
      username: f.username,
      password: f.password,
    })
    session.initialized = true
    session.setupAllowed = false
    setSession(sv)
    router.replace('/status')
  } catch (e) {
    error.value = errText(e)
  } finally {
    busy.value = false
  }
}
</script>
