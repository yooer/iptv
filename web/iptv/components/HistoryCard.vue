<template>
  <!-- 运行历史（运行状态页）：近 1 / 6 / 24 小时的输入、输出码率和观看人数，每分钟一个点 -->
  <div class="card">
    <div class="card-h">
      <div><h3>{{ mt('hist.title') }}</h3><p>{{ mt('hist.sub') }}</p></div>
      <div class="hd-r"><Seg v-model="range" :options="ranges" size="sm" /></div>
    </div>
    <div class="card-b">
      <template v-if="points.length > 1">
        <ApexChart type="area" :height="200" :series="rateSeries" :options="rateOptions" />
        <ApexChart type="line" :height="130" :series="viewerSeries" :options="viewerOptions" />
      </template>
      <Empty v-else icon="chart-line" small :title="mt('hist.empty')" />
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { ApexChart, Empty, Seg, moduleApi, moduleT, rate, usePoll } from '@zq/sdk'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const range = ref('1h')
const ranges = computed(() => ['1h', '6h', '24h'].map((v) => ({ value: v, label: mt('hist.range_' + v) })))
const points = ref([])

async function load() {
  try { points.value = (await api.get('/history?range=' + range.value)).points } catch { /* 下次再取 */ }
}
usePoll(load, 60000)
watch(range, load)

const fmt = computed(() => (range.value === '1h' ? 'HH:mm' : 'MM-dd HH:mm'))
const rateSeries = computed(() => [
  { name: mt('hist.in'), data: points.value.map((p) => [p.t * 1000, p.in_bps]) },
  { name: mt('hist.out'), data: points.value.map((p) => [p.t * 1000, p.out_bps]) },
])
const rateOptions = computed(() => ({
  colors: ['var(--s-down)', 'var(--s-up)'],
  yaxis: { min: 0, forceNiceScale: true, tickAmount: 4, labels: { minWidth: 56, formatter: (v) => (v ? rate(v) : '0') } },
  xaxis: { labels: { format: 'HH:mm' } },
  tooltip: { x: { format: fmt.value }, y: { formatter: (v) => rate(v) } },
}))
const viewerSeries = computed(() => [
  { name: mt('hist.viewers'), data: points.value.map((p) => [p.t * 1000, p.viewers]) },
  { name: mt('hist.running'), data: points.value.map((p) => [p.t * 1000, p.running || 0]) },
  { name: mt('hist.abnormal'), data: points.value.map((p) => [p.t * 1000, p.abnormal || 0]) },
])
const viewerOptions = computed(() => ({
  colors: ['var(--s-conn)', 'var(--ok)', 'var(--danger)'],
  yaxis: { min: 0, forceNiceScale: true, tickAmount: 2, labels: { minWidth: 56, formatter: (v) => Math.round(v) } },
  xaxis: { labels: { format: 'HH:mm' } },
  tooltip: { x: { format: fmt.value } },
}))
</script>
