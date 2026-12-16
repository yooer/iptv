<template>
  <!-- 小标签：类型、角色、状态文字。kind：ok 绿 / warn 橙 / bad 红 / acc 蓝 / line 虚线框；网口角色 wan 外网 / lan 内网 / biz 业务占用；不传为灰 -->
  <span class="badge" :class="cls"><Icon v-if="icon" :name="icon" :size="12" /><slot /></span>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'

const props = defineProps({ kind: String, icon: String })
// 兼容旧写法：success / warning / danger / info / primary
const ALIAS = { success: 'ok', warning: 'warn', danger: 'bad', fault: 'bad', info: 'acc', primary: 'acc' }
const cls = computed(() => ALIAS[props.kind] || props.kind || '')
</script>
