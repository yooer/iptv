<template>
  <!-- RJ45 网口外形（icons/rj45.svg）：左上指示灯表示链路，右上表示有流量 -->
  <Icon name="rj45" :size="size" class="zq-rj45" :class="{ up: link, act: active }" />
</template>

<script setup>
import Icon from './Icon.vue'
defineProps({ link: Boolean, active: Boolean, size: { type: Number, default: 44 } })
</script>

<style>
/* 图标文件里的 .body / .hole / .led 由这里按状态着色 */
.zq-rj45 { color: var(--text-3); }
.zq-rj45 .body { fill: var(--surface-3); }
.zq-rj45 .hole { fill: var(--bg); }
.zq-rj45 .led { color: var(--border-strong); }
.zq-rj45.up .led { color: var(--ok); }
.zq-rj45.up .led.act { color: var(--warn); }
.zq-rj45.up.act .led.act { animation: zq-rj45-blink .6s steps(2, start) infinite; }
@keyframes zq-rj45-blink { to { visibility: hidden; } }
</style>
