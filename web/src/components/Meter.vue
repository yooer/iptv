<template>
  <!-- 用量细进度条：value / max；达到 warn%（默认 80）变橙，达到 fault%（默认 95）变红；默认插槽可替换右侧文字 -->
  <span class="meter" :class="level">
    <span class="bar" :class="level" role="progressbar" :aria-valuenow="pct" aria-valuemin="0" aria-valuemax="100"><i :style="{ width: pct + '%' }" /></span>
    <span class="meter-t"><slot>{{ pct }}%</slot></span>
  </span>
</template>

<script setup>
import { computed } from 'vue'
const props = defineProps({ value: { type: Number, default: 0 }, max: { type: Number, default: 100 }, warn: { type: Number, default: 80 }, fault: { type: Number, default: 95 } })
const pct = computed(() => (props.max > 0 ? Math.min(100, Math.round((props.value / props.max) * 100)) : 0))
const level = computed(() => (pct.value >= props.fault ? 'bad' : pct.value >= props.warn ? 'warn' : ''))
</script>
