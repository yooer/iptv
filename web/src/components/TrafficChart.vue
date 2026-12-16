<template>
  <!-- 上下行流量曲线（ApexCharts）：两条线同图，悬停同时显示上下行，图例可点击隐藏；颜色用设计变量 --s-down / --s-up -->
  <ApexChart type="area" :height="height" :series="series" :options="options" />
</template>

<script setup>
import { computed } from 'vue'
import { rate } from '../format'
import { t } from '../i18n'
import ApexChart from './ApexChart.vue'

const props = defineProps({ rx: Array, tx: Array, points: { type: Number, default: 60 }, interval: { type: Number, default: 5 }, stamp: Number, height: { type: Number, default: 220 } })
const series = computed(() => {
  const end = props.stamp || Date.now()
  const pts = (arr) => (arr || []).map((v, i) => [end - ((arr.length - 1 - i) * props.interval * 1000), v])
  return [{ name: t('dashboard.down'), data: pts(props.rx) }, { name: t('dashboard.up'), data: pts(props.tx) }]
})
// 横轴固定为最近 points 个采样的时间窗（与 RateChart 一致），刚打开、还没有数据时不会显示成按天的刻度
const options = computed(() => {
  const end = (props.rx || []).length >= 0 ? props.stamp || Date.now() : 0 // 依赖 rx：新数据到来时时间窗跟着移动
  return {
    colors: ['var(--s-down)', 'var(--s-up)'],
    xaxis: { min: end - (props.points - 1) * props.interval * 1000, max: end },
    yaxis: { min: 0, forceNiceScale: true, tickAmount: 4, labels: { formatter: (v) => (v ? rate(v) : '0') } },
    tooltip: { y: { formatter: (v) => rate(v) } },
  }
})
</script>
