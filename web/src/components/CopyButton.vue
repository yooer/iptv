<template>
  <!-- 复制按钮：点击把 text 复制到剪贴板（不支持剪贴板接口时退回选中文本的方式），成功后提示 -->
  <button type="button" class="icon-btn sm zq-copy" :title="$t('common.copy')" :aria-label="$t('common.copy')" :disabled="!text" @click.stop="copy">
    <Icon name="copy" :size="15" />
  </button>
</template>

<script setup>
import Icon from './Icon.vue'
import { t } from '../i18n'
import { toast } from '../toast'

const props = defineProps({ text: { type: String, default: '' } })

async function copy() {
  try {
    await navigator.clipboard.writeText(props.text)
  } catch {
    const ta = document.createElement('textarea')
    ta.value = props.text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    ta.remove()
  }
  toast(t('common.copied'))
}
</script>
