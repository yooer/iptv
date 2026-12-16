<template>
  <!-- 键值列表：items 为 [{ label, value, key }] 或 [[label, value, key]]；值可用 #<key> 插槽自定义（如状态点、复制按钮）。
       grid：概况方格（固定 cols 列，默认 4 列，所在区域窄于 560px 时 2 列；格子之间细线分隔，最后一行空着的格子灰底）；
       label-width：普通两栏样式的左列宽度（默认 96px）；空值显示“—”（empty 可改） -->
  <div v-if="grid" class="kv-gw"><dl class="kv-grid" :style="{ '--kv-cols': cols }">
    <div v-for="(it, i) in list" :key="it.key ?? i">
      <dt>{{ it.label }}</dt>
      <dd><slot :name="it.key ?? 'v' + i" :item="it">{{ show(it.value) }}</slot></dd>
    </div>
    <slot />
    <!-- 补齐最后一行：宽屏按 cols 列补，手机（2 列）只显示带 f2 的那一格 -->
    <div v-for="n in fill" :key="'f' + n" class="kv-fill" :class="{ f2: n === 1 && list.length % 2 === 1 }" aria-hidden="true" />
  </dl></div>
  <dl v-else class="kv" :style="labelWidth ? { gridTemplateColumns: `${labelWidth} minmax(0, 1fr)` } : null">
    <template v-for="(it, i) in list" :key="it.key ?? i">
      <dt>{{ it.label }}</dt>
      <dd><slot :name="it.key ?? 'v' + i" :item="it">{{ show(it.value) }}</slot></dd>
    </template>
    <slot />
  </dl>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  items: { type: Array, default: () => [] },
  grid: Boolean,
  cols: { type: Number, default: 4 }, // grid 的列数（手机固定 2 列）
  labelWidth: String,
  empty: { type: String, default: '—' },
})
const list = computed(() => props.items.filter(Boolean).map((x) => (Array.isArray(x) ? { label: x[0], value: x[1], key: x[2] } : x)))
const fill = computed(() => (props.cols - (list.value.length % props.cols)) % props.cols)
const show = (v) => (v === '' || v == null ? props.empty : v)
</script>
