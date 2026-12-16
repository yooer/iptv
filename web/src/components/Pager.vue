<template>
  <!-- 通用分页：共 N 条、每页条数、页码、跳到第几页（页数多时）；每页条数由页面用 loadSize / saveSize 记在浏览器里 -->
  <nav class="pager" :aria-label="$t('common.pager')">
    <span>{{ $t('common.total', { n: total }) }}</span>
    <select class="sel" :value="size" :aria-label="$t('common.page_size')" @change="setSize(+$event.target.value)">
      <option v-for="n in SIZES" :key="n" :value="n">{{ $t('common.per_page', { n }) }}</option>
    </select>
    <div class="pager-nums">
      <button type="button" :disabled="page <= 1" :aria-label="$t('common.prev')" @click="go(page - 1)"><Icon name="chevron-left" :size="14" /></button>
      <template v-for="(p, i) in pageList" :key="i">
        <span v-if="!p" class="gap">…</span>
        <button v-else type="button" :class="{ on: p === page }" :aria-current="p === page ? 'page' : null" @click="go(p)">{{ p }}</button>
      </template>
      <button type="button" :disabled="page >= pages" :aria-label="$t('common.next')" @click="go(page + 1)"><Icon name="chevron-right" :size="14" /></button>
    </div>
    <span v-if="pages > 7" class="pager-jump">
      {{ $t('common.goto') }}
      <input class="inp num" type="number" min="1" :max="pages" :placeholder="String(page)" @keyup.enter="jump($event)" @change="jump($event)" />
      {{ $t('common.page_unit', { n: pages }) }}
    </span>
  </nav>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'

const SIZES = [10, 20, 50, 100]
const props = defineProps({ total: { type: Number, default: 0 }, page: { type: Number, default: 1 }, size: { type: Number, default: 10 } })
const emit = defineEmits(['update:page', 'update:size', 'change'])
const pages = computed(() => Math.max(1, Math.ceil(props.total / props.size)))

// 页码较多时只显示首尾和当前页附近，其余用省略号（0）
const pageList = computed(() => {
  const n = pages.value, c = props.page
  if (n <= 7) return Array.from({ length: n }, (_, i) => i + 1)
  const set = [1, n, c - 1, c, c + 1].filter((p) => p >= 1 && p <= n)
  const list = [...new Set(set)].sort((a, b) => a - b)
  const out = []
  list.forEach((p, i) => { if (i && p - list[i - 1] > 1) out.push(0); out.push(p) })
  return out
})

function go(p) {
  if (p < 1 || p > pages.value || p === props.page) return
  emit('update:page', p)
  emit('change')
}
// 跳转到第几页（超出范围时取最近的有效页）
function jump(e) {
  const v = Math.min(pages.value, Math.max(1, Math.round(+e.target.value || 0)))
  e.target.value = ''
  if (v) go(v)
}
function setSize(n) {
  emit('update:size', n)
  emit('update:page', 1)
  emit('change')
}
</script>
