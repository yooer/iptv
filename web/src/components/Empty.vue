<template>
  <!-- 空状态：图标 + 一句话 + 补充说明；默认插槽放操作按钮（如“新建”） -->
  <div class="empty" :class="{ sm: small }">
    <span class="ei"><Icon :name="icon" :size="24" /></span>
    <b>{{ title || $t('common.empty') }}</b>
    <span v-if="sub" class="sub">{{ sub }}</span>
    <div v-if="$slots.default" class="btns"><slot /></div>
  </div>
</template>

<script setup>
import Icon from './Icon.vue'
defineProps({ icon: { type: String, default: 'list' }, title: String, sub: String, small: Boolean })
</script>
