<template>
  <!-- 负载监控（需求文档 3.6）：CPU、内存、连接数、磁盘、在线终端的当前值（≥80% 橙、≥95% 红）；
       CPU 与内存一张图（画告警线），连接数、在线终端各一张，外网流量放在最后；曲线可看 1 小时 / 24 小时 / 7 天 -->
  <PageHeader :title="$t('menu.load')" :hint="$t('load.page_hint2')">
    <template #actions>
      <Seg :model-value="range" :options="RANGES.map((r) => ({ value: r, label: $t('load.range_' + r) }))" @change="setRange" />
    </template>
  </PageHeader>
  <div class="stats rich">
    <StatCard :dot="dotOf(hot(n.cpu))" :variant="hot(n.cpu)" :value="num(n.cpu)" unit="%" label="CPU" :bar="n.cpu || 0"
      :meta="[cores && $t('load.cores', { n: cores }), temp && $t('load.temp', { v: Math.round(temp) })].filter(Boolean).join(' · ') || ' '" />
    <StatCard :dot="dotOf(hot(n.mem))" :variant="hot(n.mem)" :value="num(n.mem)" unit="%" :label="$t('load.mem_l')" :bar="n.mem || 0"
      :meta="n.mem_total ? `${bytes(n.mem_used)} / ${bytes(n.mem_total)}` : ' '" />
    <StatCard :dot="dotOf(hot(connPct))" :variant="hot(connPct)" :value="n.conns != null ? fmtNum(n.conns) : '-'" :label="$t('load.conns_l')" :bar="connPct"
      :meta="n.conns_max ? $t('load.conns_cap', { max: fmtNum(n.conns_max), p: Math.round(connPct) }) : ' '" />
    <StatCard v-for="d in n.disks || []" :key="d.mount" :dot="dotOf(level(diskPct(d)))" :variant="level(diskPct(d))" :value="num(diskPct(d))" unit="%" :label="$t('load.disk2')" :bar="diskPct(d)"
      :meta="`${d.mount} ${bytes(d.used)} / ${bytes(d.total)}`" />
    <StatCard icon="device-desktop" :value="n.terminals ?? '-'" :label="$t('load.terminals')" :meta="' '" />
  </div>

  <Card :title="$t('load.cpu_mem')" icon="chart-line" :sub="$t('load.chart_sub', { r: $t('load.range_' + range), w: th.warn })">
    <ApexChart type="area" :height="260" :series="cpuMemSeries" :options="cpuMemOpts" />
  </Card>
  <div class="cols">
    <Card :title="$t('load.conns_l')" icon="chart-line" :sub="$t('load.range_' + range)">
      <RateChart :name="$t('load.conns_l')" :values="h.conns" color="var(--s-conn)" :floor="100" :format="(v) => fmtNum(Math.round(v))" :points="points" :interval="h.step || 60" :stamp="stamp" />
    </Card>
    <Card :title="$t('load.terminals')" icon="chart-line" :sub="$t('load.range_' + range)">
      <RateChart :name="$t('load.terminals')" :values="h.terminals" color="var(--s-lat)" :floor="10" :format="(v) => String(Math.round(v))" :points="points" :interval="h.step || 60" :stamp="stamp" />
    </Card>
  </div>
  <!-- 外网流量（效果图没有，保留在最后） -->
  <Card :title="$t('load.network')" icon="arrows-up-down" :sub="$t('load.range_' + range)" collapsible collapse-key="sys.load.net">
    <div class="cols ld-net">
      <RateChart :title="$t('load.down', { v: rate(n.rx || 0), pps: n.rx_pps || 0 })" :name="$t('dashboard.down')" :values="h.rx" color="var(--s-down)" :points="points" :interval="h.step || 60" :stamp="stamp" />
      <RateChart :title="$t('load.up', { v: rate(n.tx || 0), pps: n.tx_pps || 0 })" :name="$t('dashboard.up')" :values="h.tx" color="var(--s-up)" :points="points" :interval="h.step || 60" :stamp="stamp" />
    </div>
  </Card>
</template>

<script setup>
import { computed, ref } from 'vue'
import { usePoll } from '../poll'
import { get } from '../api'
import { bytes, num as fmtNum, rate } from '../format'
import { t } from '../i18n'
import { live } from '../live'
import { toastError } from '../toast'
import ApexChart from '../components/ApexChart.vue'
import Card from '../components/Card.vue'
import PageHeader from '../components/PageHeader.vue'
import RateChart from '../components/RateChart.vue'
import Seg from '../components/Seg.vue'
import StatCard from '../components/StatCard.vue'

const RANGES = ['1h', '24h', '7d']
const POINTS = { '1h': 60, '24h': 1440, '7d': 1008 }
const range = ref('24h')
const points = computed(() => POINTS[range.value])
const n = ref({})
const h = ref({ step: 60, ts: [], cpu: [], mem: [], conns: [], terminals: [], rx: [], tx: [] })
const th = ref({ warn: 80, danger: 90 })
const stamp = ref(Date.now())

const num = (v) => (v == null ? '-' : Math.round(v))
const pct = (v) => (v == null ? '-' : `${Math.round(v)}%`)
const diskPct = (d) => (d.total ? (d.used * 100) / d.total : 0)
const connPct = computed(() => (n.value.conns_max ? (n.value.conns * 100) / n.value.conns_max : 0))
// 磁盘：80% 预警（橙）、90% 告警（红）
const level = (v) => (v >= th.value.danger ? 'danger' : v >= th.value.warn ? 'warning' : '')
// CPU、内存、连接数的当前值：≥80% 橙色、≥95% 红色
const hot = (v) => (v >= 95 ? 'danger' : v >= 80 ? 'warning' : '')
const dotOf = (v) => (v === 'danger' ? 'fault' : v === 'warning' ? 'warn' : 'ok')
// 温度、核数：负载接口没有时取顶栏的实时状态
const temp = computed(() => n.value.cpu_temp || live.status.cpu_temp || 0)
const cores = computed(() => n.value.cpu_cores || live.status.cpu_cores || 0)

// CPU 与内存一张图：两条曲线 + 告警线
const cpuMemSeries = computed(() => {
  const ts = h.value.ts || []
  const pts = (a) => ts.map((x, i) => [x * 1000, a?.[i] ?? null])
  return [{ name: 'CPU', data: pts(h.value.cpu) }, { name: t('load.mem_l'), data: pts(h.value.mem) }]
})
const cpuMemOpts = computed(() => ({
  colors: ['var(--s-down)', 'var(--s-conn)'],
  xaxis: { type: 'datetime', labels: { datetimeUTC: false } },
  yaxis: { min: 0, max: 100, tickAmount: 4, labels: { formatter: (v) => Math.round(v) + '%' } },
  tooltip: { x: { format: range.value === '7d' ? 'MM-dd HH:mm' : 'HH:mm' }, y: { formatter: (v) => (v == null ? '—' : Math.round(v) + '%') } },
  annotations: { yaxis: [{ y: th.value.warn, borderColor: 'var(--warn)', strokeDashArray: 4, label: { text: t('load.warn_line', { v: th.value.warn }), borderWidth: 0, style: { background: 'transparent', color: 'var(--warn)' } } }] },
  legend: { show: true, position: 'bottom', horizontalAlign: 'left' },
}))

async function load() {
  try {
    const rng = range.value
    const r = await get('/system/load?range=' + rng)
    if (rng !== range.value) return // 已切换范围
    n.value = r.now
    h.value = r.history
    th.value = { warn: r.warn, danger: r.danger }
    // 最后一点的时间（7 天曲线每 10 分钟一点，不一定是现在）
    const ts = r.history.ts || []
    stamp.value = ts.length ? ts[ts.length - 1] * 1000 : Date.now()
  } catch (e) { toastError(e) }
}
function setRange(r) {
  range.value = r
  load()
}
// 统一轮询（页面隐藏时暂停）：周期按范围，1 小时 10 秒、24 小时 1 分钟、7 天 5 分钟（曲线点间隔分别是 1 分钟、1 分钟、10 分钟）
const PERIOD = { '1h': 10000, '24h': 60000, '7d': 300000 }
usePoll(load, () => PERIOD[range.value])
</script>

<style scoped>
.ld-net { margin: 0; }
</style>
