<template>
  <AuthShell :title="$t('auth.setup_title')" :subtitle="$t('auth.setup_subtitle')">
    <div v-if="!session.setupAllowed" class="au-warn">
      <Icon name="alert-triangle" :size="16" /><span>{{ $t('auth.lan_only') }}</span>
    </div>
    <form v-else class="au-form" autocomplete="off" novalidate @submit.prevent="submit">
      <!-- 设备语言：只能在这里选择（重置管理员后可重选） -->
      <div class="au-fld">
        <label class="au-l req" for="su-lang">{{ $t('lang.label') }}</label>
        <select id="su-lang" v-model="f.lang" class="inp" @change="setLang(f.lang)">
          <option v-for="l in langs" :key="l" :value="l">{{ LANGS[l] || l }}</option>
        </select>
        <div class="hint">{{ $t('lang.hint') }}</div>
      </div>
      <div class="au-fld">
        <label class="au-l req" for="su-user">{{ $t('auth.admin_account') }}</label>
        <input id="su-user" v-model.trim="f.username" class="inp" :placeholder="$t('auth.username_ph')" autocomplete="username" spellcheck="false" autocapitalize="off" />
      </div>
      <div class="au-fld">
        <label class="au-l" for="su-name">{{ $t('auth.display_name') }}</label>
        <input id="su-name" v-model.trim="f.display_name" class="inp" :placeholder="$t('auth.display_name_ph')" />
      </div>
      <div class="au-fld">
        <label class="au-l req" for="su-pw">{{ $t('auth.password') }}</label>
        <PasswordInput id="su-pw" v-model="f.password" :placeholder="$t('auth.password_ph')" autocomplete="new-password" />
        <PasswordRules :password="f.password" />
      </div>
      <div class="au-fld">
        <label class="au-l req" for="su-pw2">{{ $t('auth.confirm_password') }}</label>
        <PasswordInput id="su-pw2" v-model="f.confirm" :placeholder="$t('auth.confirm_ph')" autocomplete="new-password" />
      </div>
      <div class="au-err" role="alert">{{ error }}</div>
      <button class="btn pri block" :class="{ busy }" :disabled="busy">{{ busy ? $t('auth.creating') : $t('auth.create_login') }}</button>
    </form>
  </AuthShell>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import AuthShell from './AuthShell.vue'
import PasswordInput from './PasswordInput.vue'
import PasswordRules from './PasswordRules.vue'
import Icon from '../components/Icon.vue'
import { post } from '../api'
import { session, setSession } from '../session'
import { loadState } from '../router'
import { LANGS, errText, setLang, t } from '../i18n'

const router = useRouter()
const langs = computed(() => (session.languages.length ? session.languages : Object.keys(LANGS)))
const f = reactive({ lang: session.lang, username: '', display_name: '', password: '', confirm: '' })
const error = ref('')
const busy = ref(false)

async function submit() {
  error.value = ''
  if (f.password !== f.confirm) { error.value = t('auth.mismatch'); return }
  busy.value = true
  try {
    setSession(await post('/auth/setup', { lang: f.lang, username: f.username, display_name: f.display_name, password: f.password }))
    session.initialized = true
    session.lang = f.lang
    router.replace('/dashboard')
  } catch (e) {
    error.value = errText(e)
    if (e.status === 409) { await loadState(); router.replace('/login') }
  } finally { busy.value = false }
}
</script>
