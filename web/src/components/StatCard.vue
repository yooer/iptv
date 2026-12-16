<template>
  <!-- 统计块：小图标（或状态点）+ 名称、大号等宽数字（可带单位）、下面一行补充说明（meta 或默认插槽）、可选用量条。
       variant：success 正常（图标绿）/ warning 留意（数字和图标橙）/ danger 故障（数字和图标红）/ primary 或空（普通）；
       dot：用状态点代替图标（ok / warn / fault / off）；bar：0–100 的用量条（≥80 橙、≥95 红，或用 bar-level 指定）；
       有 to 时整块可点击跳转（悬停边框变主色）；再加 fill-hover 时悬停整块变成主色浅底白字（首页 DHCP 剩余地址，需求文档 3.1）。 -->
  <component :is="to ? 'router-link' : 'div'" :to="to" class="stat" :class="[cls, { 'fill-hover': fillHover && to, 'has-bar': bar != null }]">
    <div class="lab">
      <StatusDot v-if="dot" :level="dot" />
      <Icon v-else-if="icon" :name="icon" :size="15" />
      <span class="trunc">{{ label }}</span>
      <Icon v-if="to" name="chevron-right" :size="14" class="stat-go" />
    </div>
    <div class="val num"><TweenText :text="value" /><small v-if="unit">{{ unit }}</small></div>
    <div v-if="meta || $slots.default" class="meta"><slot>{{ meta }}</slot></div>
    <div v-if="bar != null" class="bar" :class="barCls"><i :style="{ width: Math.max(0, Math.min(100, bar)) + '%' }" /></div>
  </component>
</template>

<script setup>
import TweenText from './TweenText.vue'
import { computed } from 'vue'
import Icon from './Icon.vue'
import StatusDot from './StatusDot.vue'

const props = defineProps({
  value: [String, Number], label: String, icon: String, to: [String, Object], variant: String, unit: String, meta: String, fillHover: Boolean,
  dot: String, bar: Number, barLevel: String,
})
const KIND = { success: 'ok', ok: 'ok', warning: 'warn', warn: 'warn', danger: 'bad', fault: 'bad', primary: 'acc', info: 'acc' }
const cls = computed(() => KIND[props.variant] || '')
const barCls = computed(() => {
  if (props.barLevel) return KIND[props.barLevel] || props.barLevel
  return props.bar >= 95 ? 'bad' : props.bar >= 80 ? 'warn' : ''
})
</script>
