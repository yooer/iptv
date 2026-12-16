<template>
  <!-- 开启两步验证（账号菜单的“两步验证”弹窗、系统要求管理员开启时的设置页共用）：
       1 输入当前密码 → 2 扫二维码（或手动输入密钥）并输入一次动态码确认 → 3 显示恢复码（只显示这一次），确认已保存后完成 -->
  <div class="form tfa-enroll">
    <template v-if="step === 'pw'">
      <p class="tfa-p">{{ $t('tfa.intro') }}</p>
      <div class="fld">
        <label class="req" for="tfa-pw">{{ $t('tfa.current_password') }}</label>
        <PasswordInput id="tfa-pw" v-model="pw" @keydown.enter.prevent="begin" />
      </div>
      <Note v-if="error" kind="bad">{{ error }}</Note>
      <div class="tfa-act">
        <button type="button" class="btn pri" :class="{ busy }" :disabled="busy || !pw" @click="begin">{{ $t('common.next') }}</button>
      </div>
    </template>

    <template v-else-if="step === 'scan'">
      <ol class="tfa-steps">
        <li>{{ $t('tfa.step_app') }}</li>
        <li>{{ $t('tfa.step_scan') }}</li>
        <li>{{ $t('tfa.step_code') }}</li>
      </ol>
      <div class="tfa-qr">
        <img :src="qr" :alt="$t('tfa.qr_alt')" width="148" height="148" />
        <div class="tfa-key">
          <span class="tfa-key-l">{{ $t('tfa.manual_key') }}</span>
          <span class="tfa-key-v"><b class="mono">{{ grouped }}</b><CopyButton :text="setup.secret" /></span>
          <span class="tfa-key-l">{{ $t('tfa.manual_hint', { account: setup.account }) }}</span>
        </div>
      </div>
      <div class="fld">
        <label class="req" for="tfa-code">{{ $t('tfa.code_label') }}</label>
        <input id="tfa-code" ref="codeEl" :value="code" class="inp mono tfa-code-inp" inputmode="numeric" autocomplete="one-time-code" maxlength="6"
          placeholder="000000" spellcheck="false" @input="onCode" @keydown.enter.prevent="enable" />
      </div>
      <Note v-if="error" kind="bad">{{ error }}</Note>
      <div class="tfa-act">
        <button type="button" class="btn ghost" :disabled="busy" @click="restart">{{ $t('common.back') }}</button>
        <button type="button" class="btn pri" :class="{ busy }" :disabled="busy || code.length !== 6" @click="enable">{{ $t('tfa.enable') }}</button>
      </div>
    </template>

    <template v-else>
      <Note kind="ok" :title="$t('tfa.enabled_title')">{{ $t('tfa.enabled_hint') }}</Note>
      <RecoveryCodes :codes="codes" />
      <label class="check-row"><input v-model="saved" type="checkbox" class="chk" />{{ $t('tfa.saved_check') }}</label>
      <div class="tfa-act">
        <button type="button" class="btn pri" :disabled="!saved" @click="$emit('done')">{{ $t('tfa.finish') }}</button>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, nextTick, ref } from 'vue'
import qrcode from 'qrcode-generator'
import CopyButton from '../components/CopyButton.vue'
import Note from '../components/Note.vue'
import PasswordInput from './PasswordInput.vue'
import RecoveryCodes from './RecoveryCodes.vue'
import { post } from '../api'
import { errText } from '../i18n'
import { session } from '../session'

// enabled：已启用（进入显示恢复码这一步）；done：用户确认已保存恢复码
const emit = defineEmits(['enabled', 'done'])
const step = ref('pw')
const pw = ref('')
const code = ref('')
const setup = ref({ secret: '', uri: '', account: '' })
const codes = ref([])
const saved = ref(false)
const error = ref('')
const busy = ref(false)
const codeEl = ref(null)

// 二维码内容是 otpauth:// 地址；用 qrcode-generator 生成 GIF data URL（不用内联 svg）
const qr = computed(() => {
  try {
    const q = qrcode(0, 'M')
    q.addData(setup.value.uri)
    q.make()
    return q.createDataURL(4, 2)
  } catch { return '' }
})
// 密钥每 4 位一组，方便手动输入
const grouped = computed(() => setup.value.secret.replace(/(.{4})(?=.)/g, '$1 '))

function onCode(e) {
  code.value = e.target.value.replace(/\D/g, '').slice(0, 6)
  e.target.value = code.value
}

async function begin() {
  if (!pw.value || busy.value) return
  error.value = ''
  busy.value = true
  try {
    setup.value = await post('/me/2fa/setup', { password: pw.value })
    pw.value = ''
    code.value = ''
    step.value = 'scan'
    nextTick(() => codeEl.value?.focus())
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

async function enable() {
  if (code.value.length !== 6 || busy.value) return
  error.value = ''
  busy.value = true
  try {
    const r = await post('/me/2fa/enable', { code: code.value })
    codes.value = r.recovery_codes || []
    setup.value = { secret: '', uri: '', account: '' } // 密钥不再留在页面上
    step.value = 'codes'
    if (session.user) session.user.two_factor = true
    emit('enabled')
  } catch (e) {
    error.value = errText(e)
    code.value = ''
    // 超时或输错太多次：回到第一步重新开始
    if (e.code === 'auth.otp_setup_expired') { step.value = 'pw'; setup.value = { secret: '', uri: '', account: '' } }
  } finally { busy.value = false }
}

function restart() {
  step.value = 'pw'
  error.value = ''
  code.value = ''
  setup.value = { secret: '', uri: '', account: '' }
}
</script>
