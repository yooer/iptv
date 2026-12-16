<template>
  <!-- 数字补间文字：text 变化时，如果只是里面的数字变了（单位、其他文字都没变，如“588 Mbps”→“612 Mbps”），
       数字在 duration 毫秒内平滑过渡到新值（小数位数取新值的）；单位变了（Kbps → Mbps）或文字结构变了就直接换。
       系统设置了“减少动态效果”、页面隐藏时不做动画。最多 30 帧/秒，动画结束后不再占用 CPU -->
  <span class="zq-tween">{{ shown }}</span>
</template>

<script setup>
import { onBeforeUnmount, ref, watch } from 'vue'

const props = defineProps({
  text: { type: [String, Number], default: '' },
  duration: { type: Number, default: 700 },
})
const reduce = typeof matchMedia === 'function' ? matchMedia('(prefers-reduced-motion: reduce)') : null
// 数字（含千分位 12,345 和小数）
const NUM = /\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?/g
const parse = (s) => {
  const nums = []
  const skel = s.replace(NUM, (m) => { nums.push({ v: +m.replace(/,/g, ''), dec: (m.split('.')[1] || '').length, comma: m.includes(',') }); return '\u0000' })
  return { skel, nums }
}
const fmt = (n, v) => (n.comma ? v.toLocaleString('en', { minimumFractionDigits: n.dec, maximumFractionDigits: n.dec }) : v.toFixed(n.dec))
const render = (skel, nums, vals) => { let i = 0; return skel.replace(/\u0000/g, () => fmt(nums[i], vals[i++])) }

const shown = ref(String(props.text ?? ''))
let cur = parse(shown.value)
let vals = cur.nums.map((n) => n.v) // 当前显示的数值
let raf = 0

watch(() => props.text, (t) => {
  const next = parse(String(t ?? ''))
  cancelAnimationFrame(raf)
  raf = 0
  const same = next.skel === cur.skel && next.nums.length === cur.nums.length
  if (!same || reduce?.matches || document.hidden || !next.nums.length) {
    cur = next
    vals = next.nums.map((n) => n.v)
    shown.value = String(t ?? '')
    return
  }
  const from = vals.slice(), to = next.nums.map((n) => n.v)
  cur = next
  const t0 = performance.now()
  let wrote = 0
  const step = (now) => {
    const k = Math.min(1, (now - t0) / props.duration)
    const e = 1 - (1 - k) ** 3 // 先快后慢
    vals = from.map((a, i) => a + (to[i] - a) * e)
    if (k >= 1 || now - wrote >= 33) { shown.value = render(next.skel, next.nums, k >= 1 ? to : vals); wrote = now }
    raf = k < 1 ? requestAnimationFrame(step) : 0
  }
  raf = requestAnimationFrame(step)
})
onBeforeUnmount(() => cancelAnimationFrame(raf))
</script>
