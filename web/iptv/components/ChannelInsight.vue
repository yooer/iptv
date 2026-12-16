<template>
  <!-- 频道的运行历史（码率曲线、状态时间条、可用率）和最近事件 -->
  <div class="form">
    <div class="inl">
      <Seg v-model="range" :options="ranges" size="sm" />
      <span class="grow" />
      <span v-if="avail != null" class="muted">{{ mt('hist.avail', { p: avail }) }}</span>
    </div>
    <template v-if="points.length > 1">
      <ApexChart type="area" :height="150" :series="series" :options="options" />
      <div class="ci-bar" role="img" :aria-label="mt('hist.state_bar')">
        <i v-for="(s, i) in segs" :key="i" :class="'st' + s.state" :style="{ width: s.w + '%' }" :title="s.title" />
      </div>
      <div class="ci-leg">
        <span v-for="k in [1, 2, 3, 4, 0]" :key="k"><i :class="'st' + k" />{{ mt('hist.state_' + k) }}</span>
      </div>
    </template>
    <Empty v-else icon="chart-line" small :title="mt('hist.empty')" />

    <h4 class="ci-h">{{ mt('hist.events') }}</h4>
    <div v-if="events.length" class="ci-ev">
      <div v-for="(e, i) in events" :key="i" class="ci-ev-it">
        <span class="mono faint ci-t">{{ time(e.t) }}</span>
        <StatusDot :level="evLevel(e.kind)">{{ evText(e) }}</StatusDot>
      </div>
    </div>
    <div v-else class="hint">{{ mt('hist.no_events') }}</div>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ApexChart, Empty, Seg, StatusDot, datetime, errText, moduleApi, moduleT, rate, usePoll } from '@zq/sdk'
import { sourceText } from '../common.js'

const props = defineProps({ id: String })
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const range = ref('1h')
const ranges = computed(() => ['1h', '6h', '24h'].map((v) => ({ value: v, label: mt('hist.range_' + v) })))
const points = ref([])
const interval = ref(60)
const events = ref([])

async function load() {
  if (!props.id) return
  try {
    const [h, e] = await Promise.all([api.get(`/channels/${props.id}/history?range=${range.value}`), api.get(`/channels/${props.id}/events`)])
    points.value = h.points
    interval.value = h.interval || 60
    events.value = e
  } catch { /* 下次再取 */ }
}
watch(() => [props.id, range.value], () => { points.value = []; events.value = []; load() }, { immediate: true })
usePoll(load, 30000, { immediate: false })

const series = computed(() => [{ name: mt('ch.bitrate'), data: points.value.map((p) => [p.t * 1000, p.bitrate]) }])
const options = computed(() => ({
  colors: ['var(--s-down)'],
  yaxis: { min: 0, forceNiceScale: true, tickAmount: 3, labels: { minWidth: 56, formatter: (v) => (v ? rate(v) : '0') } },
  xaxis: { labels: { format: 'HH:mm' } },
  tooltip: { x: { format: range.value === '1h' ? 'HH:mm' : 'MM-dd HH:mm' }, y: { formatter: (v) => rate(v) } },
}))
// 状态时间条：相邻同状态的点合成一段
const time = (t) => datetime(t).slice(5, 16)
const segs = computed(() => {
  const p = points.value
  const out = []
  for (let i = 0; i < p.length; i++) {
    const last = out[out.length - 1]
    if (last && last.state === p[i].state) { last.n++; last.to = p[i].t; continue }
    out.push({ state: p[i].state, n: 1, from: p[i].t, to: p[i].t })
  }
  return out.map((s) => ({ ...s, w: (s.n / p.length) * 100, title: `${time(s.from)} – ${time(s.to + interval.value)}  ${mt('hist.state_' + s.state)}` }))
})
// 可用率：运行的时间里正常的占比
const avail = computed(() => {
  const run = points.value.filter((p) => p.state !== 0)
  if (!run.length) return null
  return Math.round((run.filter((p) => p.state === 1).length / run.length) * 1000) / 10
})

const EV_LEVEL = { up: 'ok', back: 'ok', start: 'info', retry: 'info', stop: 'off', down: 'warn', switch: 'warn', picture: 'warn', ffmpeg: 'warn', failed: 'fault' }
const evLevel = (k) => EV_LEVEL[k] || 'off'
function evText(e) {
  const p = { source: sourceText(e.source), error: e.error ? errText(e.error) : '', reason: e.detail ? mt('ev.reason_' + e.detail) : '', picture: e.detail ? mt('picture.' + e.detail) : '' }
  return mt('ev.' + e.kind, p)
}
</script>

<style scoped>
.ci-bar { display: flex; height: 10px; border-radius: 5px; overflow: hidden; background: var(--surface-3); }
.ci-bar i { display: block; height: 100%; min-width: 1px; }
.st0 { background: var(--border-strong); }
.st1 { background: var(--ok); }
.st2 { background: var(--warn); }
.st3 { background: var(--danger); }
.st4 { background: var(--s-lat); }
.ci-leg { display: flex; flex-wrap: wrap; gap: 4px 14px; font-size: var(--fs-12); color: var(--text-3); }
.ci-leg i { display: inline-block; width: 8px; height: 8px; border-radius: 2px; margin-right: 5px; }
.ci-h { margin: 6px 0 0; font-size: var(--fs-12); font-weight: 500; color: var(--text-3); }
.ci-ev { display: flex; flex-direction: column; gap: 6px; max-height: 300px; overflow-y: auto; }
.ci-ev-it { display: flex; gap: 10px; align-items: baseline; min-width: 0; }
.ci-ev-it > :last-child { min-width: 0; overflow-wrap: anywhere; }
.ci-t { flex: none; font-size: var(--fs-12); }
</style>
