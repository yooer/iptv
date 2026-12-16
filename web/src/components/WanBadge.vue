<template>
  <!-- 外网状态：已连接（薄荷绿 #58CBA5）/ 未连接（#DC3545），白色文字。只看联网检测结果，不看网线 -->
  <span class="zq-wan-badge" :class="online ? 'on' : 'off'">{{ online ? $t('link.wan_on') : $t('link.wan_off') }}</span>
</template>

<script setup>
defineProps({ online: Boolean })
</script>
