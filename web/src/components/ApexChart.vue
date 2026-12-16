<template>
  <!-- ApexCharts 封装（MIT）：统一主题；options/series 变化时增量更新，不重建（同一时刻两者都变只重画一次）。
       颜色可以直接写设计变量（如 'var(--s-down)'）：渲染前换成当前主题下的实际颜色，切换深浅主题时自动重新着色。
       时间窗向左滑动的实时曲线自动平滑滚动（chartlive.js），各页面不用改。 -->
  <div ref="el" class="zq-apex" :style="{ minHeight: height + 'px' }" />
</template>

<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { dark } from '../theme'
import { createLive } from './chartlive'

const props = defineProps({
  type: { type: String, default: 'area' },
  height: { type: Number, default: 220 },
  series: { type: Array, default: () => [] },
  options: { type: Object, default: () => ({}) },
})
const el = ref(null)
let chart = null
const lv = createLive()

// 统一主题：清新简洁，细网格、柔和面积填充、悬停十字线和数值浮层，不用工具栏和花哨动画；颜色全部来自设计变量
function base() {
  return {
    chart: {
      type: props.type, height: props.height, fontFamily: 'inherit', parentHeightOffset: 0, background: 'transparent', foreColor: 'var(--text-2)',
      // 只跟随父元素大小重画（ResizeObserver，销毁时一起断开）；不监听窗口大小：窗口刚变就切换页面时，延迟的重画会落在已移除的图表上报错
      redrawOnWindowResize: false, redrawOnParentResize: true,
      toolbar: { show: false }, zoom: { enabled: false }, animations: { enabled: true, easing: 'easeinout', speed: 300, dynamicAnimation: { speed: 300 } },
    },
    // 没有指定颜色时按数据系列变量依次取色
    colors: ['var(--s-down)', 'var(--s-up)', 'var(--s-conn)', 'var(--s-lat)', 'var(--ok)', 'var(--warn)', 'var(--danger)'],
    dataLabels: { enabled: false },
    stroke: { curve: 'smooth', width: 2 },
    fill: { type: 'solid', opacity: props.type === 'area' ? 0.1 : 1 },
    grid: { borderColor: 'var(--grid)', strokeDashArray: 3, padding: { left: 6, right: 6, top: -8, bottom: 0 } },
    legend: { show: true, position: 'top', horizontalAlign: 'right', fontSize: '12px', labels: { colors: 'var(--text-2)' }, markers: { size: 5, offsetX: -2 }, itemMargin: { horizontal: 8 } },
    tooltip: { theme: dark.value ? 'dark' : 'light', shared: true, intersect: false, x: { format: 'HH:mm:ss' }, style: { fontSize: '12px' } },
    // 时间刻度统一用数字格式（跨日“11-10”、日内“14:20”），不出现英文月份“10 Nov”
    xaxis: { type: 'datetime', tickAmount: 6, labels: { datetimeUTC: false, hideOverlappingLabels: true, style: { colors: 'var(--text-3)', fontSize: '11px' },
      datetimeFormatter: { year: 'yyyy', month: 'yyyy-MM', day: 'MM-dd', hour: 'HH:mm', minute: 'HH:mm', second: 'HH:mm:ss' } }, axisBorder: { show: false }, axisTicks: { show: false },
      crosshairs: { show: true, stroke: { color: 'var(--border-strong)', width: 1, dashArray: 3 } }, tooltip: { enabled: false } },
    yaxis: { labels: { style: { colors: 'var(--text-3)', fontSize: '11px' } } },
    markers: { size: 0, strokeColors: 'var(--surface)', hover: { size: 4 } },
    states: { hover: { filter: { type: 'lighten', value: 0.06 } }, active: { filter: { type: 'none' } } },
    // 手机上横轴只留 3 个刻度，避免时间标签挤在一起
    responsive: [{ breakpoint: 576, options: { xaxis: { tickAmount: 3 } } }],
  }
}

// 复制普通对象和数组（函数原样保留），同时把字符串里的 var(--x) 换成当前主题的颜色：
// ApexCharts 会往传入的配置里写内部数据（如注解、多纵轴），不复制的话会改到页面的响应式数据，深度监听时无限递归
function copy(v, cs) {
  if (typeof v === 'string') return cs && v.includes('var(--') ? v.replace(/var\((--[\w-]+)\)/g, (m, n) => cs.getPropertyValue(n).trim() || m) : v
  if (Array.isArray(v)) return v.map((x) => copy(x, cs))
  if (v && typeof v === 'object' && Object.getPrototypeOf(v) === Object.prototype) {
    const out = {}
    for (const [k, x] of Object.entries(v)) out[k] = copy(x, cs)
    return out
  }
  return v
}

// 简单的深合并：组件传入的 options 覆盖主题（结果是新对象，不引用传入的数据）
function merge(a, b) {
  const out = copy(a)
  for (const [k, v] of Object.entries(b || {})) {
    out[k] = v && typeof v === 'object' && !Array.isArray(v) && out[k] && typeof out[k] === 'object' && !Array.isArray(out[k]) ? merge(out[k], v) : copy(v)
  }
  return out
}
const styles = () => getComputedStyle(document.documentElement)
// 绘制完（首次和每次更新）：实时滚动的图调整裁剪；页面自己传的 chart.events 照常调用
const rendered = () => lv.fixClip(el.value)
function build(extra) {
  const o = copy(merge(merge(base(), props.options), extra || {}), styles())
  const ev = o.chart.events || {}
  o.chart.events = { ...ev,
    mounted: (c, x) => { rendered(); ev.mounted?.(c, x) },
    updated: (c, x) => { rendered(); ev.updated?.(c, x) },
  }
  return o
}

// 离开页面时图表可能还在首次绘制（异步）：等绘制完再销毁，否则 ApexCharts 在已经移除的元素上量出宽度 NaN 并报错
let dead = false
let drawn = null
// ApexCharts 跟随父元素大小重画时先等 150ms（resizeTimer），销毁时不会清掉这个计时器：
// 切换页面后计时器照样触发，在已经移除的元素上重画，报 width NaN、translate(NaN…)。
// 所以重画前检查元素还在页面上、宽度不为 0（隐藏的页签里宽度为 0，显示出来时会再触发一次），卸载时清掉计时器。
const stopTimer = (c) => clearTimeout(c?.w?.globals?.resizeTimer)
onMounted(async () => {
  const { default: ApexCharts } = await import('apexcharts')
  if (!el.value || dead) return
  lv.prepare(props.series, props.options?.xaxis, 0) // 记下第一次的时间窗
  lv.observe(el.value)
  const c = new ApexCharts(el.value, { ...build(), series: copy(props.series, styles()) })
  const redraw = c._windowResize?.bind(c)
  if (redraw) c._windowResize = () => { if (!dead && el.value?.isConnected && el.value.clientWidth > 0) redraw() }
  chart = c
  drawn = c.render()
})
onBeforeUnmount(() => {
  dead = true
  lv.dispose()
  const c = chart
  chart = null
  if (!c) return
  stopTimer(c)
  Promise.resolve(drawn).catch(() => {}).finally(() => { stopTimer(c); c.destroy() })
})
// 数据、配置变化：合并到同一个微任务里只更新一次（原来两者同时变化时会连画两遍）。
// 实时滚动的图：关闭 ApexCharts 动画、一次重画，再由 chartlive 平移；其他图：只有数据变时保留 ApexCharts 的过渡动画
let pend = null
function schedule(kind) {
  if (!pend) { pend = { series: false, options: false }; nextTick(flush) }
  pend[kind] = true
}
function flush() {
  const p = pend
  pend = null
  if (!chart || dead || !p) return
  const xaxis = merge(base().xaxis, props.options?.xaxis || {})
  const { series, extra } = lv.prepare(props.series, xaxis, chart.w?.globals?.gridWidth || 0)
  if (lv.live || p.options) chart.updateOptions({ ...build(extra), series: copy(series, styles()) }, false, false)
  else chart.updateSeries(copy(series, styles()), true)
}
watch(() => props.series, () => schedule('series'), { deep: true })
watch(() => props.options, () => schedule('options'), { deep: true })
// 切换深浅主题：按新主题的颜色重画
watch(dark, () => schedule('options'))
</script>

