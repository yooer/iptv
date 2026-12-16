<template>
  <!-- 账号菜单 → 两步验证：未开启时走开启流程；已开启时显示状态，可重新生成恢复码、关闭（都要输入当前密码或动态码） -->
  <Modal :open="open" :title="$t('tfa.title')" @close="close">
    <div v-if="!st" class="faint">{{ $t('common.loading') }}</div>
    <TwoFactorEnroll v-else-if="enrolling" @enabled="onEnabled" @done="close" />
    <div v-else class="form">
      <div class="tfa-state">
        <StatusDot level="ok">{{ $t('tfa.on') }}</StatusDot>
        <span class="faint">{{ $t('tfa.on_since', { t: datetime(st.enabled_at) }) }}</span>
      </div>
      <p class="tfa-p" :class="{ 'tfa-low': st.recovery_left <= 3 }">{{ $t('tfa.recovery_left', { n: st.recovery_left }) }}</p>
      <Note v-if="st.required" kind="info">{{ $t('tfa.required_note') }}</Note>

      <!-- 重新生成后显示新的恢复码 -->
      <template v-if="newCodes.length">
        <RecoveryCodes :codes="newCodes" />
        <div class="tfa-act"><button type="button" class="btn pri" @click="newCodes = []; act = ''">{{ $t('tfa.finish') }}</button></div>
      </template>

      <!-- 确认身份：当前密码或动态码（恢复码）二选一 -->
      <template v-else-if="act">
        <div class="tfa-sep" />
        <b class="tfa-act-h">{{ act === 'off' ? $t('tfa.disable') : $t('tfa.regen') }}</b>
        <Seg v-model="by" :options="[{ value: 'code', label: $t('tfa.by_code') }, { value: 'password', label: $t('tfa.by_password') }]" />
        <div class="fld">
          <label class="req" for="tfa-id">{{ by === 'code' ? $t('tfa.code_or_recovery') : $t('tfa.current_password') }}</label>
          <PasswordInput v-if="by === 'password'" id="tfa-id" v-model="secret" @keydown.enter.prevent="confirm" />
          <input v-else id="tfa-id" v-model.trim="secret" class="inp mono" autocomplete="one-time-code" maxlength="11" placeholder="000000" spellcheck="false" @keydown.enter.prevent="confirm" />
        </div>
        <Note v-if="error" kind="bad">{{ error }}</Note>
        <div class="tfa-act">
          <button type="button" class="btn ghost" :disabled="busy" @click="act = ''">{{ $t('common.cancel') }}</button>
          <button type="button" class="btn" :class="[act === 'off' ? 'dg' : 'pri', { busy }]" :disabled="busy || !secret" @click="confirm">
            {{ act === 'off' ? $t('tfa.disable') : $t('tfa.regen') }}
          </button>
        </div>
      </template>

      <div v-else class="tfa-act start">
        <button type="button" class="btn" @click="start('regen')"><Icon name="refresh" :size="14" />{{ $t('tfa.regen') }}</button>
        <button type="button" class="btn danger" :disabled="st.required" :title="st.required ? $t('tfa.required_note') : ''" @click="start('off')">
          <Icon name="lock" :size="14" />{{ $t('tfa.disable') }}
        </button>
      </div>
    </div>
  </Modal>
</template>

<script setup>
import { ref, watch } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import Note from '../components/Note.vue'
import Seg from '../components/Seg.vue'
import StatusDot from '../components/StatusDot.vue'
import PasswordInput from './PasswordInput.vue'
import RecoveryCodes from './RecoveryCodes.vue'
import TwoFactorEnroll from './TwoFactorEnroll.vue'
import { get, post } from '../api'
import { datetime } from '../format'
import { errText, t } from '../i18n'
import { session } from '../session'
import { toast, toastError } from '../toast'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close'])
const st = ref(null)
const enrolling = ref(false) // 打开时没有开启：显示开启流程，直到用户点“完成”
const act = ref('') // off 关闭 / regen 重新生成恢复码
const by = ref('code')
const secret = ref('')
const error = ref('')
const busy = ref(false)
const newCodes = ref([])

async function load() {
  try {
    st.value = await get('/me/2fa')
    enrolling.value = !st.value.enabled
  } catch (e) { toastError(e); emit('close') }
}
watch(() => props.open, (v) => {
  if (!v) return
  st.value = null
  act.value = ''
  newCodes.value = []
  load()
})

function onEnabled() { if (st.value) st.value.enabled = true }
function close() {
  secret.value = ''
  emit('close')
}
function start(a) {
  act.value = a
  by.value = 'code'
  secret.value = ''
  error.value = ''
}
async function confirm() {
  if (!secret.value || busy.value) return
  error.value = ''
  busy.value = true
  const body = by.value === 'password' ? { password: secret.value } : { code: secret.value }
  try {
    if (act.value === 'off') {
      await post('/me/2fa/disable', body)
      if (session.user) session.user.two_factor = false
      toast(t('tfa.disabled'))
      close()
    } else {
      newCodes.value = (await post('/me/2fa/recovery', body)).recovery_codes || []
      st.value.recovery_left = newCodes.value.length
    }
    secret.value = ''
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>
