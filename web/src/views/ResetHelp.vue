<template>
  <!-- 忘记密码：管理页面不能自助找回（不发短信、邮件），只能在设备控制台重置；这里写清楚步骤（未登录可看） -->
  <AuthShell :title="$t('auth.reset_title')" :subtitle="$t('auth.reset_sub')">
    <ol class="au-steps">
      <li>{{ $t('auth.reset_s1') }}<small>{{ $t('auth.reset_s1_h') }}</small></li>
      <li>{{ $t('auth.reset_s2') }}<small>{{ $t('auth.reset_s2_h') }}</small></li>
      <li>{{ $t('auth.reset_s3') }}<small>{{ $t('auth.reset_s3_h') }}</small></li>
    </ol>
    <p class="au-note au-note-l">{{ $t('auth.reset_other') }}</p>
    <router-link to="/login" class="btn pri block">{{ $t('auth.back_login') }}</router-link>
  </AuthShell>
</template>

<script setup>
import AuthShell from './AuthShell.vue'
</script>
