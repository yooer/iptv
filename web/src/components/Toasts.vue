<template>
  <!-- 顶部居中的提示：成功自动消失；错误常驻，点“×”关闭（样式见 styles/overlay.css） -->
  <div class="toasts" aria-live="polite">
    <div v-for="t in toasts" :key="t.id" class="toast" :class="KIND[t.type] || ''" :role="t.type === 'danger' ? 'alert' : 'status'">
      <Icon :name="ICON[t.type] || 'info-circle'" :size="16" />
      <span>{{ t.message }}</span>
      <button v-if="t.type === 'danger'" type="button" class="x" :aria-label="$t('common.close')" @click="closeToast(t.id)"><Icon name="x" :size="14" /></button>
    </div>
  </div>
</template>

<script setup>
import Icon from './Icon.vue'
import { closeToast, toasts } from '../toast'

// toast(message, type) 的 type：success / info / warning / danger
const KIND = { success: 'ok', warning: 'warn', danger: 'bad' }
const ICON = { success: 'circle-check', warning: 'alert-triangle', danger: 'circle-x', info: 'info-circle' }
</script>
