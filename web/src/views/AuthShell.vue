<template>
  <!-- 登录、首次创建管理员的外框：深色背景，居中一列（样式见 styles/auth.css） -->
  <div class="auth">
    <div class="au-col">
      <div class="au-brand"><Icon name="brand" :size="36" /><span class="au-word">{{ $t('app.logo') }}</span></div>
      <div class="au-name">{{ $t('app.name') }}</div>
      <div v-if="title" class="au-h"><b>{{ title }}</b><span v-if="subtitle">{{ subtitle }}</span></div>
      <slot />
    </div>
    <div class="au-foot">{{ $t('app.name') }} · {{ $t('app.short') }}</div>
  </div>
</template>

<script setup>
import Icon from '../components/Icon.vue'
defineProps({ title: String, subtitle: String })
</script>
