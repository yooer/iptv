<template>
  <!-- 轻量标签（表格里的类型、状态、模式）：12px 常规字重、无底色，按 tone 着色；dot 时前面加一个色点、文字用正文色（bad 仍为红字）。
       tone：ok 绿 / warn 橙 / bad 红 / info 主色 / muted 灰 / wan 外网蓝 / lan 内网青 / biz 业务紫；不传为次要文字色。
       需要强调的地方（数量少、要醒目）仍用 Badge -->
  <span class="chip zq-chip" :class="[tone && 't-' + tone, { 'has-dot': dot }]"><i v-if="dot" class="zq-chip-d" /><Icon v-if="icon" :name="icon" :size="13" /><slot /></span>
</template>

<script setup>
import Icon from './Icon.vue'

defineProps({ tone: String, dot: Boolean, icon: String })
</script>
