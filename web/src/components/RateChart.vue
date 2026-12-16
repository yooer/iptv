<template>
  <!-- 单条速率曲线（ApexCharts）：悬停显示十字线和该时刻数值；标题里的数字补间（TweenText）；接口与原来一致 -->
  <div class="zq-rc">
    <div class="zq-rc-title"><TweenText :text="title" /></div>
    <ApexChart type="area" :height="height" :series="series" :options="options" />
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { rate } from '../format'
import ApexChart from './ApexChart.vue'
import TweenText from './TweenText.vue'

const props = defineProps({
  title: String,
  values: { type: Array, default: () => [] }, // bit/s，最后一个是最新值
  color: { type: String, default: 'var(--s-down)' }, // 可写设计变量，随深浅主题变化
  points: { type: Number, default: 60 },
  interval: { type: Number, default: 5 }, // 采样间隔（秒）
  stamp: { type: Number, default: 0 }, // 最新一点的时间（毫秒）
  format: Function, // 数值文字（默认按速率显示），如百分比、连接数
  fixedMax: Number, // 固定纵轴上限（百分比用 100）
  floor: { type: Number, default: 8000 }, // 自动纵轴的最小上限
  height: { type: Number, default: 150 },
  name: String, // 图例/浮层里的名称，默认用标题
})
const fmt = (v) => (props.format ? props.format(v) : v ? rate(v) : '0')
const endTs = () => props.stamp || Date.now()
const series = computed(() => {
  const end = endTs()
  const n = props.values.length
  return [{ name: props.name || props.title || '', data: props.values.map((v, i) => [end - (n - 1 - i) * props.interval * 1000, v]) }]
})
const max = computed(() => {
  if (props.fixedMax) return props.fixedMax
  const m = Math.max(props.floor, ...props.values)
  const p = 10 ** Math.floor(Math.log10(m))
  return [1, 2, 5, 10].map((k) => k * p).find((v) => v >= m)
})
const options = computed(() => {
  const end = props.values.length >= 0 ? endTs() : 0 // 依赖 values：新数据到来时时间窗跟着移动
  return {
  colors: [props.color],
  legend: { show: false },
  // 横轴固定为最近 points 个采样的时间窗，没有数据时也不会显示成按天的刻度
  xaxis: { min: end - (props.points - 1) * props.interval * 1000, max: end },
  yaxis: { min: 0, max: max.value, tickAmount: 2, labels: { formatter: (v) => fmt(v) } },
  tooltip: { y: { formatter: (v) => fmt(v) } },
  }
})
</script>

<style scoped>
.zq-rc-title { font-size: var(--fs-12); color: var(--text-3); margin-bottom: 2px; }
</style>
