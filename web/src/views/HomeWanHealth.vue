<template>
  <!-- 首页“外网健康”：每条线路近 24 小时的可用率、当前延迟和丢包、签约带宽，下面 24 格每格 1 小时（掉过线红、延迟高橙、正常绿、没有数据灰）。
       数据取路由系统的线路监控（与首页共用订阅）和每条线路的当天历史（每 5 分钟刷新一次，不另外采集） -->
  <Card :title="$t('home.wan_health')" icon="linemon">
    <template #actions><span class="faint wh-sub">{{ $t('home.wh_sub') }}</span></template>
    <Empty v-if="loaded && !rows.length" small icon="world" :title="$t('home.wh_none')" />
    <div v-for="r in rows" :key="r.name" class="wh-row">
      <div class="wh-h">
        <span class="dot" :class="r.dot" />
        <b class="trunc">{{ r.label }}</b>
        <span v-if="r.bw" class="wh-bw faint num" :title="$t('home.wh_bw_tip')">{{ r.bw }}</span>
        <span v-if="r.port" class="faint mono wh-port">{{ r.port }}</span>
        <span class="wh-av num" :class="r.avTone">{{ r.avail }}</span>
      </div>
      <div class="wh-m">
        <span>{{ $t('home.wh_lat') }} <b class="num">{{ r.lat }}</b></span>
        <span>{{ $t('home.wh_loss') }} <b class="num">{{ r.loss }}</b></span>
        <span v-if="r.down" class="wh-down">{{ r.down }}</span>
        <span class="grow" />
        <span>{{ $t('home.wh_avail') }}</span>
      </div>
      <div class="wh-bars" role="img" :aria-label="$t('home.wh_bars_aria', { name: r.label, v: r.avail })">
        <i v-for="(c, i) in r.cells" :key="i" :class="c.lv" :title="c.tip" />
      </div>
      <div class="wh-ax"><span>{{ axis[0] }}</span><span>{{ axis[1] }}</span><span>{{ axis[2] }}</span><span>{{ $t('home.wh_now') }}</span></div>
    </div>
  </Card>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import Card from '../components/Card.vue'
import Empty from '../components/Empty.vue'
import { get } from '../api'
import { t } from '../i18n'
import { usePoll, useSubscribe } from '../poll'
import { ifaceText } from '../alertfmt'

const HOUR = 3600
const linesSub = useSubscribe('/m/router/monitor/lines', 10000)
const lines = computed(() => (linesSub.data.value || []).filter((l) => !l.disabled))
const hist = ref({}) // 线路名 → { points, events }
const loaded = ref(false)
const stamp = ref(Date.now())

// 每 5 分钟取一次各线路的当天历史（每 5 分钟一点 + 通断记录）
async function loadHist() {
  const names = lines.value.map((l) => l.name)
  if (!names.length) { loaded.value = !!linesSub.data.value; return }
  const out = {}
  await Promise.all(names.map(async (n) => {
    try { out[n] = await get(`/m/router/monitor/lines/${encodeURIComponent(n)}/history?range=day`) } catch { out[n] = null }
  }))
  hist.value = out
  stamp.value = Date.now()
  loaded.value = true
}
usePoll(loadHist, 300000)
// 线路列表第一次到达（或线路增减）时补取历史
let lastNames = ''
const namesKey = computed(() => lines.value.map((l) => l.name).join(','))
watch(namesKey, (k) => { if (k !== lastNames) { lastNames = k; loadHist() } })

// 掉线区间：按通断记录（含起点之前最近的一条）拼出 [开始, 结束)
function downSpans(events, from, to) {
  const list = [...(events || [])].sort((a, b) => a.ts - b.ts)
  const out = []
  let start = null
  for (const e of list) {
    if (e.event === 'down' && start == null) start = e.ts
    else if (e.event === 'up' && start != null) { out.push([start, e.ts]); start = null }
  }
  if (start != null) out.push([start, to])
  return out.map(([a, b]) => [Math.max(a, from), Math.min(b, to)]).filter(([a, b]) => b > a)
}
const overlap = (spans, a, b) => spans.reduce((s, [x, y]) => s + Math.max(0, Math.min(b, y) - Math.max(a, x)), 0)
const p2 = (n) => String(n).padStart(2, '0')
const hm = (ts) => { const d = new Date(ts * 1000); return `${p2(d.getHours())}:${p2(d.getMinutes())}` }

const rows = computed(() => {
  const to = Math.floor(stamp.value / 1000)
  const from = to - 24 * HOUR
  return lines.value.map((l) => {
    const h = hist.value[l.name]
    const spans = h ? downSpans(h.events, from, to) : []
    const pts = (h?.points || []).filter((p) => p.ts >= from)
    const cells = []
    for (let i = 0; i < 24; i++) {
      const a = from + i * HOUR, b = a + HOUR
      const down = overlap(spans, a, b)
      const lat = pts.filter((p) => p.ts >= a && p.ts < b && p.lat >= 0).map((p) => p.lat)
      const avg = lat.length ? Math.round(lat.reduce((s, x) => s + x, 0) / lat.length) : null
      const lv = down > 0 ? 'bad' : avg == null ? 'none' : avg > 100 ? 'warn' : ''
      const tip = `${hm(a)}–${hm(b)} · ` + (down > 0 ? t('home.wh_cell_down', { m: Math.max(1, Math.round(down / 60)) }) : avg == null ? t('home.wh_cell_none') : t('home.wh_cell_lat', { v: avg }))
      cells.push({ lv, tip })
    }
    // 可用率：近 24 小时里没有掉线的比例（没有历史数据时不显示）
    const total = overlap(spans, from, to)
    const avail = h ? Math.max(0, 100 - total / (24 * HOUR) * 100) : null
    const d = l.detect || {}
    const online = !!d.online
    const latV = online ? (d.avg_lat || d.latency) : null
    const lossV = online && d.loss >= 0 ? d.loss : null
    const c = l.contract
    return {
      name: l.name,
      label: l.label || ifaceText(l.name),
      port: l.port || '',
      bw: c && (c.down || c.up) ? t('home.wh_bw', { d: c.down || 0, u: c.up || 0 }) : '',
      dot: !online ? 'bad' : d.quality ? 'warn' : 'ok',
      lat: latV != null ? `${latV} ms` : '—',
      loss: lossV != null ? `${lossV}%` : '—',
      down: l.down?.count ? t('home.wh_down_today', { n: l.down.count }) : '',
      avail: avail == null ? '—' : `${avail >= 99.995 ? '100' : avail.toFixed(2)}%`,
      avTone: avail == null ? '' : avail < 95 ? 'bad' : avail < 99.5 ? 'warn' : '',
      cells,
    }
  })
})
// 横轴：起点、两个中间刻度、现在
const axis = computed(() => {
  const to = Math.floor(stamp.value / 1000)
  return [hm(to - 24 * HOUR), hm(to - 16 * HOUR), hm(to - 8 * HOUR)]
})
</script>

<style scoped>
.wh-sub { font-size: var(--fs-12); white-space: nowrap; }
.wh-row { padding: 12px 0; border-top: 1px solid var(--line); }
.wh-row:first-of-type { border-top: 0; padding-top: 2px; }
.wh-h { display: flex; align-items: center; gap: 8px; min-width: 0; }
.wh-h b { font-weight: 600; min-width: 0; }
.wh-bw, .wh-port { font-size: var(--fs-12); white-space: nowrap; }
.wh-av { margin-left: auto; font-weight: 600; font-size: var(--fs-16); }
.wh-av.warn { color: var(--warn); }
.wh-av.bad { color: var(--danger); }
.wh-m { display: flex; flex-wrap: wrap; gap: 4px 16px; color: var(--text-3); font-size: var(--fs-12); margin: 4px 0 8px; }
.wh-m b { color: var(--text); font-weight: 500; }
.wh-down { color: var(--danger); }
.wh-bars { display: flex; gap: 3px; height: 22px; }
.wh-bars i { flex: 1; border-radius: 2px; background: var(--ok); opacity: .8; }
.wh-bars i.warn { background: var(--warn); opacity: .9; }
.wh-bars i.bad { background: var(--danger); opacity: .9; }
.wh-bars i.none { background: var(--surface-3); opacity: 1; }
.wh-bars i:hover { opacity: 1; transform: scaleY(1.12); }
.wh-ax { display: flex; justify-content: space-between; color: var(--text-3); font-size: var(--fs-11); margin-top: 4px; }
@media (max-width: 760px) {
  .wh-port { display: none; }
  .wh-bars { gap: 2px; }
}
</style>
