<template>
  <!-- 提示条：kind 为 info 蓝 / ok 绿 / warn 橙 / bad 红，不传为灰；title 为加粗的第一行，默认插槽为说明；#actions 放右侧按钮
       （按钮和第一行文字、图标居中对齐，不撑高提示条，见 controls.css .note-act） -->
  <div class="note" :class="cls" :role="cls === 'bad' || cls === 'warn' ? 'alert' : 'note'">
    <Icon :name="icon || ICON[cls] || 'info-circle'" :size="15" />
    <div class="grow">
      <b v-if="title" class="note-t">{{ title }}</b>
      <div v-if="$slots.default"><slot /></div>
    </div>
    <div v-if="$slots.actions" class="note-act"><slot name="actions" /></div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'

const props = defineProps({ kind: String, title: String, icon: String })
const ALIAS = { success: 'ok', warning: 'warn', danger: 'bad', error: 'bad', primary: 'info' }
const ICON = { ok: 'circle-check', warn: 'alert-triangle', bad: 'circle-x', info: 'info-circle' }
const cls = computed(() => ALIAS[props.kind] || props.kind || '')
</script>

<style scoped>
.note-t { display: block; font-weight: 600; }
.note-t + div { margin-top: 2px; }
</style>
