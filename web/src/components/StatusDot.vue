<template>
  <!-- 状态点 + 文字。level：ok 正常（绿）/ warn 留意（橙）/ fault 故障（红，文字也红）/ off 未使用或停用（灰）/ info 信息（蓝）；
       pulse 为实时在线的呼吸效果 -->
  <span class="chip" :class="cls"><span class="dot" :class="[cls || 'off', { pulse }]" /><span v-if="$slots.default"><slot /></span></span>
</template>

<script setup>
import { computed } from 'vue'
const props = defineProps({ level: { type: String, default: 'off' }, pulse: Boolean })
const MAP = { ok: 'ok', warn: 'warn', fault: 'bad', bad: 'bad', off: 'off', info: 'acc', acc: 'acc' }
const cls = computed(() => MAP[props.level] || 'off')
</script>
