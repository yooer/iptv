<template>
  <Modal :open="open" :title="$t('password.change_title')" @close="close">
    <div class="form">
      <div class="fld">
        <label class="req" for="cp-old">{{ $t('password.old') }}</label>
        <PasswordInput id="cp-old" v-model="f.old" />
      </div>
      <div class="fld">
        <label class="req" for="cp-new">{{ $t('password.new') }}</label>
        <PasswordInput id="cp-new" v-model="f.new" autocomplete="new-password" />
        <PasswordRules :password="f.new" />
      </div>
      <div class="fld">
        <label class="req" for="cp-confirm">{{ $t('password.confirm_new') }}</label>
        <PasswordInput id="cp-confirm" v-model="f.confirm" autocomplete="new-password" />
      </div>
      <div class="faint">{{ $t('password.change_hint') }}</div>
      <div v-if="error" class="note bad" role="alert"><Icon name="circle-x" :size="15" /><span>{{ error }}</span></div>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="close">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy }" :disabled="busy" @click="submit">{{ $t('common.save') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { reactive, ref } from 'vue'
import Modal from '../components/Modal.vue'
import Icon from '../components/Icon.vue'
import PasswordInput from './PasswordInput.vue'
import PasswordRules from './PasswordRules.vue'
import { put } from '../api'
import { toast } from '../toast'
import { errText, t } from '../i18n'

defineProps({ open: Boolean })
const emit = defineEmits(['close'])
const f = reactive({ old: '', new: '', confirm: '' })
const error = ref('')
const busy = ref(false)

function close() { Object.assign(f, { old: '', new: '', confirm: '' }); error.value = ''; emit('close') }
async function submit() {
  error.value = ''
  if (f.new !== f.confirm) { error.value = t('password.mismatch'); return }
  busy.value = true
  try {
    await put('/me/password', { old_password: f.old, new_password: f.new })
    toast(t('password.changed'))
    close()
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>
