<template>
  <!-- 两步验证恢复码：只在开启、重新生成时显示一次；可复制、下载为文本文件 -->
  <div class="tfa-codes-wrap">
    <Note kind="warn" :title="$t('tfa.codes_title')">{{ $t('tfa.codes_hint') }}</Note>
    <ol class="tfa-codes mono">
      <li v-for="c in codes" :key="c">{{ c }}</li>
    </ol>
    <div class="tfa-codes-act">
      <button type="button" class="btn sm" @click="copy"><Icon name="copy" :size="14" />{{ $t('tfa.copy_codes') }}</button>
      <button type="button" class="btn sm" @click="download"><Icon name="download" :size="14" />{{ $t('tfa.download_codes') }}</button>
    </div>
  </div>
</template>

<script setup>
import Icon from '../components/Icon.vue'
import Note from '../components/Note.vue'
import { session } from '../session'
import { t } from '../i18n'
import { toast } from '../toast'

const props = defineProps({ codes: { type: Array, required: true } })

const text = () => [t('tfa.codes_file_title', { user: session.user?.username || '' }), '', ...props.codes, '', t('tfa.codes_file_hint')].join('\n')

async function copy() {
  try { await navigator.clipboard.writeText(props.codes.join('\n')) } catch {
    const ta = document.createElement('textarea')
    ta.value = props.codes.join('\n')
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    ta.remove()
  }
  toast(t('common.copied'))
}

function download() {
  const url = URL.createObjectURL(new Blob([text() + '\n'], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `zhuoqu-recovery-${session.user?.username || 'codes'}.txt`
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
</script>
