<template>
  <!-- 存储（系统设置 → 维护）：硬盘分区布局（双系统）、数据分区用量和保存档位、各类记录的占用与手动清理、三档上限对照 -->
  <PageHeader :title="$t('menu.storage')" :hint="$t('storage.page_hint')">
    <template #actions>
      <button type="button" class="btn ghost" :class="{ busy: loading }" @click="load(true)"><Icon name="refresh" :size="14" />{{ $t('common.refresh') }}</button>
    </template>
  </PageHeader>

  <!-- 分区布局 -->
  <div class="card">
    <div class="card-h">
      <div><h3><Icon name="hdd" :size="16" />{{ $t('storage.layout') }}</h3><p>{{ diskText }}</p></div>
      <div v-if="s.slot.current" class="hd-r"><Badge kind="ok"><span class="dot ok" />{{ $t('storage.boot_from', { slot: slotName(s.slot.current) }) }}</Badge></div>
    </div>
    <div class="card-b">
      <Note v-if="s.note" kind="info">{{ $t('storage.note_' + s.note) }}</Note>
      <Empty v-else-if="!parts.length" small icon="hdd" :title="loaded ? $t('storage.no_parts') : $t('common.loading')" />
      <template v-else>
        <div class="st-bar" role="img" :aria-label="parts.map((p) => `${partName(p)} ${bytes(p.size)}`).join('，')">
          <span v-for="p in parts" :key="p.n" class="st-seg" :style="{ flex: `${p.size} 1 0`, background: `var(${COLORS[p.role]})` }" :title="`${partName(p)} · ${bytes(p.size)}`">
            <b v-if="p.role === 'data'">{{ partName(p) }}</b>
          </span>
        </div>
        <template v-if="sysParts.length">
          <div class="st-zcap"><span class="st-brk" :style="{ width: zoomPct + '%' }" /><span class="faint">{{ $t('storage.zoom', { v: bytes(sysBytes) }) }}</span></div>
          <div class="st-bar st-zoom" aria-hidden="true">
            <span v-for="p in sysParts" :key="p.n" class="st-seg" :class="{ sm: p.role === 'boot' }" :style="{ flex: `${Math.max(p.size, sysBytes * 0.08)} 1 0`, background: `var(${COLORS[p.role]})` }">
              <b v-if="p.role !== 'boot'">{{ partName(p) }}</b>
            </span>
          </div>
        </template>
        <ul class="st-leg">
          <li v-for="p in parts" :key="p.n">
            <i :style="{ background: `var(${COLORS[p.role]})` }" />
            <div class="st-lt">
              <b>{{ partName(p) }}</b>
              <Badge v-if="slotOf(p) && slotOf(p) === s.slot.current" kind="ok">{{ $t('storage.current') }}</Badge>
              <Badge v-else-if="slotOf(p) && slotOf(p) === s.slot.other">{{ $t('storage.standby') }}</Badge>
              <span class="faint">{{ partNote(p) }}</span>
            </div>
            <span class="num st-lsz">{{ bytes(p.size) }}</span>
          </li>
        </ul>
        <div class="help st-gap"><Icon name="info-circle" :size="13" /><span>{{ $t('storage.ab_hint') }}</span></div>
      </template>
    </div>
  </div>

  <!-- 数据盘（基座 1.0.5）：独立硬盘、RAID -->
  <StorageDataDisk />

  <!-- 数据分区用量 -->
  <div class="card">
    <div class="card-h">
      <div><h3><Icon name="database" :size="16" />{{ $t('storage.data') }}</h3><p><span class="mono">/data</span> · {{ s.data.mounted ? $t('storage.data_total', { v: bytes(s.data.total) }) : $t('storage.data_shared') }}</p></div>
      <div class="hd-r"><Badge kind="acc">{{ $t('storage.tier_is', { t: tierName(s.caps.tier) }) }}</Badge></div>
    </div>
    <div class="card-b">
      <div class="st-big"><b class="num">{{ bytes(s.data.used) }}</b><span class="faint">/ {{ bytes(s.data.total) }} · {{ $t('storage.used') }} <span class="num" :class="{ 'warn-t': overGuard }">{{ s.data.percent }}%</span></span></div>
      <div class="st-meter" role="img" :aria-label="$t('storage.meter_aria', { p: s.data.percent, g: s.data.guard })">
        <div class="st-mb"><span v-for="g in groups" :key="g.key" :style="{ width: pctOf(g.bytes) + '%', background: `var(${g.color})` }" :title="`${g.label} · ${bytes(g.bytes)}`" /></div>
        <span class="st-wl" :style="{ left: s.data.guard + '%' }"><em>{{ s.data.guard }}%</em></span>
      </div>
      <div class="st-ul">
        <span v-for="g in groups" :key="g.key"><i :style="{ background: `var(${g.color})` }" />{{ g.label }}<b class="num">{{ bytes(g.bytes) }}</b></span>
      </div>
      <Note :kind="overGuard ? 'warn' : 'info'" class="st-gap">{{ $t(overGuard ? 'storage.over_guard' : 'storage.under_guard', { g: s.data.guard }) }}</Note>
      <div class="st-tier" role="list" :aria-label="$t('storage.tier')">
        <div v-for="x in TIERS" :key="x.key" role="listitem" :class="{ on: x.key === s.caps.tier }">
          <b>{{ tierName(x.key) }}</b><span class="num">{{ $t('storage.range_' + x.key) }}</span><em v-if="x.key === s.caps.tier">{{ $t('storage.current') }}</em>
        </div>
      </div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('storage.tier_hint') }}</span></div>
    </div>
  </div>

  <!-- 硬盘健康（SMART，基座每天 03:00 读一次） -->
  <div v-for="d in s.smart" :key="d.dev" class="card">
    <div class="card-h">
      <div><h3><Icon name="hdd" :size="16" />{{ $t('storage.health') }}<span v-if="s.smart.length > 1" class="faint st-dev mono"> {{ d.dev }}</span></h3>
        <p>{{ $t('storage.health_sub') }}<template v-if="d.read_at"> · {{ $t('storage.read_at', { t: relTime(d.read_at) }) }}</template></p></div>
    </div>
    <div class="card-b">
      <KV grid :items="[
        [$t('storage.h_model'), d.model], [$t('storage.h_kind'), [kindName(d.kind), d.link].filter(Boolean).join(' · ')],
        [$t('storage.h_hours'), '', 'hours'], [$t('storage.h_status'), '', 'st'],
        [$t('storage.h_life'), d.life_left >= 0 ? d.life_left + '%' : ''], [$t('storage.h_written'), d.written >= 0 ? bytes(d.written) : ''],
        [$t('storage.h_temp'), d.temp >= 0 ? d.temp + ' °C' : ''], [$t('storage.h_bad'), d.bad >= 0 ? num(d.bad) : ''],
      ]">
        <template #hours><span v-if="d.hours > 0"><span class="num">{{ $t('storage.h_hours_v', { n: num(d.hours) }) }}</span> <span class="faint">{{ $t('storage.h_days', { n: Math.round(d.hours / 24) }) }}</span></span><span v-else>—</span></template>
        <template #st><StatusDot :level="SMART_DOT[d.status] || 'off'">{{ $t('storage.smart_' + (d.status || 'unknown')) }}</StatusDot></template>
      </KV>
      <Note v-if="d.status === 'unknown'" class="st-gap">{{ $t('storage.smart_unknown_hint') }}</Note>
      <Note v-else-if="d.status === 'fail' || d.status === 'warn'" :kind="d.status === 'fail' ? 'bad' : 'warn'" class="st-gap">{{ $t('storage.smart_' + d.status + '_hint') }}</Note>
    </div>
  </div>

  <!-- 各类记录 -->
  <div class="card">
    <div class="card-h"><div><h3><Icon name="list" :size="16" />{{ $t('storage.records') }}</h3><p>{{ $t('storage.records_sub', { t: tierName(s.caps.tier) }) }}</p></div></div>
    <div class="tbl-wrap">
      <table class="tbl st-rec">
        <thead><tr><th>{{ $t('storage.c_kind') }}</th><th class="hide-sm">{{ $t('storage.c_cap') }}</th><th>{{ $t('storage.c_used') }}</th><th class="hide-md hide-sm">{{ $t('storage.c_keep') }}</th><th class="r">{{ $t('list.ops') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in records" :key="r.key">
            <td class="wrap st-kind"><b>{{ $t('storage.k_' + r.key) }}</b><span class="sub2">{{ $t('storage.d_' + r.key) }}</span></td>
            <td class="num hide-sm">{{ capText(r) }}</td>
            <td class="wrap st-cur">
              <span class="num">{{ usedText(r) }}</span>
              <Meter v-if="r.key === 'weblog' && r.max_rows" :value="r.rows" :max="r.max_rows" />
            </td>
            <td class="wrap hide-md hide-sm"><span class="num">{{ keepText(r) }}</span><span class="sub2">{{ keepSub(r) }}</span></td>
            <td class="r">
              <div class="st-ops">
                <router-link v-if="LINKS[r.key]" :to="LINKS[r.key].to" class="btn link" :title="$t(LINKS[r.key].label)"><Icon :name="LINKS[r.key].icon" :size="14" /><span class="t">{{ $t(LINKS[r.key].label) }}</span></router-link>
                <button v-if="r.clean" type="button" class="btn link danger" :disabled="!r.bytes && !r.rows" :title="$t('storage.clean')" @click="askClean(r)"><Icon name="trash" :size="14" /><span class="t">{{ $t('storage.clean') }}</span></button>
              </div>
            </td>
          </tr>
          <tr v-if="loaded && !records.length"><td colspan="5"><Empty small icon="list" :title="$t('storage.no_records')" /></td></tr>
        </tbody>
      </table>
    </div>
  </div>

  <!-- 三档上限对照 -->
  <div class="card">
    <div class="card-h"><div><h3><Icon name="layers" :size="16" />{{ $t('storage.tiers') }}</h3><p>{{ $t('storage.tiers_sub') }}</p></div></div>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead><tr>
          <th>{{ $t('storage.c_kind') }}</th>
          <th v-for="x in TIERS" :key="x.key" :class="{ 'st-on': x.key === s.caps.tier, 'hide-sm': x.key !== s.caps.tier }">
            {{ tierName(x.key) }}（{{ $t('storage.range_' + x.key) }}）<template v-if="x.key === s.caps.tier"> · {{ $t('storage.current') }}</template>
          </th>
        </tr></thead>
        <tbody>
          <tr v-for="row in tierRows" :key="row.key">
            <td><b>{{ $t('storage.k_' + row.key) }}</b></td>
            <td v-for="x in TIERS" :key="x.key" class="wrap" :class="{ faint: x.key !== s.caps.tier, 'hide-sm': x.key !== s.caps.tier }">{{ row.text(x.key === s.caps.tier ? s.caps : x) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <!-- 清理确认：只能用按钮关闭；可选清理范围 -->
  <Modal :open="cl.open" :title="cl.rec ? $t('storage.clean_title', { name: $t('storage.k_' + cl.rec.key) }) : ''" @close="cl.open = false">
    <template v-if="cl.rec">
      <p>{{ $t('storage.clean_now', { v: usedText(cl.rec) }) }}</p>
      <div class="st-rng">
        <span class="faint">{{ $t('storage.clean_range') }}</span>
        <Seg v-model="cl.days" :options="[{ value: 90, label: $t('storage.before', { n: 90 }) }, { value: 30, label: $t('storage.before', { n: 30 }) }, { value: 0, label: $t('storage.all') }]" />
      </div>
      <Note v-if="cl.rec.key === 'weblog'" kind="warn">{{ $t('storage.weblog_warn') }}</Note>
      <Note v-if="cl.error" kind="bad" class="st-gap">{{ cl.error }}</Note>
    </template>
    <template #footer>
      <button type="button" class="btn ghost" @click="cl.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn dg" :class="{ busy: cl.busy }" @click="doClean">{{ $t('storage.clean') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, post } from '../api'
import { bytes, num, relTime } from '../format'
import { errText, locale, t } from '../i18n'
import { session } from '../session'
import { toast, toastError } from '../toast'
import Badge from '../components/Badge.vue'
import KV from '../components/KV.vue'
import StatusDot from '../components/StatusDot.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import Meter from '../components/Meter.vue'
import Modal from '../components/Modal.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import Seg from '../components/Seg.vue'
import StorageDataDisk from './StorageDataDisk.vue'

// 分区颜色（设计变量，随深浅主题变化）
const COLORS = { boot: '--text-3', sys_a: '--accent', sys_b: '--s-conn', data: '--s-up' }
const GB = 1024 ** 3
// 三档上限：与 pkg/storage 的 CapsFor 一致（当前档位那一列用接口返回的实际值）
const TIERS = [
  { key: 'small', weblog_rows: 3_000_000, weblog_max_days: 180, weblog_default_days: 60, monitor_minute_days: 7, monitor_hour_days: 90, capture_bytes: GB, log_rows: 100_000, log_days: 90 },
  { key: 'medium', weblog_rows: 10_000_000, weblog_max_days: 365, weblog_default_days: 90, monitor_minute_days: 14, monitor_hour_days: 180, capture_bytes: 2 * GB, log_rows: 300_000, log_days: 180 },
  { key: 'large', weblog_rows: 30_000_000, weblog_max_days: 365, weblog_default_days: 180, monitor_minute_days: 30, monitor_hour_days: 365, capture_bytes: 4 * GB, log_rows: 1_000_000, log_days: 180 },
]
// 各类记录的跳转：去设置保存天数，或打开对应页面
const LINKS = {
  weblog: { to: '/m/router/behavior', icon: 'settings', label: 'storage.go_set' },
  monitor_min: { to: '/m/router/monitor', icon: 'chevron-right', label: 'storage.go_view' },
  monitor_hour: { to: '/m/router/monitor', icon: 'chevron-right', label: 'storage.go_view' },
  capture: { to: '/m/router/tools', icon: 'chevron-right', label: 'storage.go_view' },
  logs: { to: '/logs/system', icon: 'chevron-right', label: 'storage.go_view' },
}
// 记录归到用量条的哪一组
const GROUP_OF = { weblog: 'weblog', monitor_min: 'monitor', monitor_hour: 'monitor', capture: 'capture', logs: 'logs' }
const GROUPS = [['weblog', '--accent'], ['monitor', '--s-up'], ['logs', '--s-conn'], ['capture', '--s-lat'], ['other', '--text-3']]

const s = reactive({ disk: null, parts: [], note: '', slot: {}, data: { total: 0, used: 0, percent: 0, guard: 70, mounted: false }, caps: {}, records: [], smart: [] })
// 硬盘健康
const SMART_DOT = { ok: 'ok', warn: 'warn', fail: 'fault', unknown: 'off' }
const kindName = (k) => (k ? t('storage.kind_' + k) : '')
const routerRecs = ref([])
const loaded = ref(false)
const loading = ref(false)
const hasRouter = computed(() => session.modules.some((m) => m.name === 'router'))

// 路由系统的记录（网站浏览、监控、抓包）由模块接口提供；没装路由系统或接口出错时不显示
async function loadRouter() {
  if (!hasRouter.value) { routerRecs.value = []; return }
  try { routerRecs.value = ((await get('/m/router/storage')).records || []).map((r) => ({ ...r, src: 'router' })) } catch { routerRecs.value = [] }
}
async function load(manual) {
  loading.value = true
  try {
    const [base] = await Promise.all([get('/system/storage'), loadRouter()])
    Object.assign(s, base)
    if (manual) toast(t('storage.refreshed'))
  } catch (e) { toastError(e) } finally { loaded.value = true; loading.value = false }
}
onMounted(() => load(false))
// 直接打开本页时模块清单可能晚一点才读到：读到后再取路由系统的记录
watch(hasRouter, loadRouter)

// ---------- 分区 ----------
const parts = computed(() => s.parts || [])
const sysParts = computed(() => parts.value.filter((p) => p.role !== 'data'))
const sysBytes = computed(() => sysParts.value.reduce((a, p) => a + p.size, 0))
const allBytes = computed(() => parts.value.reduce((a, p) => a + p.size, 0))
const zoomPct = computed(() => (allBytes.value ? Math.max(3, (sysBytes.value / allBytes.value) * 100) : 0))
const slotOf = (p) => (p.role === 'sys_a' ? 'a' : p.role === 'sys_b' ? 'b' : '')
const slotName = (x) => t('storage.sys_' + x)
const partName = (p) => t('storage.p_' + p.role)
function partNote(p) {
  const x = slotOf(p)
  if (!x) return t('storage.pn_' + p.role)
  if (x === s.slot.current) return t('storage.pn_current', { v: s.slot.current_version || '-' })
  if (x === s.slot.other) return s.slot.other_version ? t('storage.pn_other', { v: s.slot.other_version }) : t('storage.pn_other_none')
  return ''
}
const diskText = computed(() => {
  const d = s.disk
  if (!d) return loaded.value ? t('storage.no_disk') : ''
  return [d.model || d.name, bytes(d.size), d.ssd ? t('hw.ssd') : t('hw.hdd')].filter(Boolean).join(' · ')
})

// ---------- 数据分区用量 ----------
const overGuard = computed(() => s.data.percent > s.data.guard)
const records = computed(() => [...routerRecs.value, ...(s.records || []).map((r) => ({ ...r, src: 'base' }))])
const pctOf = (b) => (s.data.total ? Math.min(100, (b / s.data.total) * 100) : 0)
// 用量按类别分组：各类记录的占用 + 其他（系统程序、升级包、备份、缓存）
const groups = computed(() => {
  const sum = {}
  for (const r of records.value) {
    const g = GROUP_OF[r.key] || 'other'
    sum[g] = (sum[g] || 0) + (r.bytes || 0)
  }
  const known = Object.values(sum).reduce((a, b) => a + b, 0)
  sum.other = (sum.other || 0) + Math.max(0, (s.data.used || 0) - known)
  return GROUPS.filter(([k]) => k in sum).map(([key, color]) => ({ key, color, label: t('storage.g_' + key), bytes: sum[key] }))
})

// ---------- 各类记录的文字 ----------
const zh = () => locale() === 'zh-CN'
// 条数：中文按“万”，英文用千分位
const rowsText = (n) => (zh() && n >= 10000 ? t('storage.n_wan', { n: +(n / 10000).toFixed(n % 10000 ? 1 : 0) }) : t('storage.n_rows', { n: Number(n || 0).toLocaleString('en') }))
function capText(r) {
  switch (r.key) {
    case 'weblog': return rowsText(r.max_rows)
    case 'monitor_min': case 'monitor_hour': return t('storage.days', { n: r.days })
    case 'capture': return t('storage.per_file', { v: bytes(r.max_bytes) })
    case 'logs': return t('storage.per_kind', { v: rowsText(r.max_rows) })
    default: return '-'
  }
}
function usedText(r) {
  if (r.key === 'monitor_min' || r.key === 'monitor_hour' || r.key === 'capture') return bytes(r.bytes)
  return `${rowsText(r.rows)} · ${bytes(r.bytes)}`
}
function keepText(r) {
  if (r.key === 'capture') return t('storage.keep_manual')
  return r.days ? t('storage.days', { n: r.days }) : '-'
}
function keepSub(r) {
  switch (r.key) {
    case 'weblog': return t('storage.keep_weblog', { d: r.default_days, m: r.max_days })
    case 'monitor_min': case 'monitor_hour': return t('storage.keep_roll')
    case 'capture': return t('storage.keep_capture')
    case 'logs': return t('storage.keep_logs')
    default: return ''
  }
}

// ---------- 三档对照 ----------
const tierName = (k) => (k ? t('storage.tier_' + k) : '-')
const tierRows = computed(() => [
  ...(hasRouter.value ? [
    { key: 'weblog', text: (c) => t('storage.t_weblog', { r: rowsText(c.weblog_rows), m: c.weblog_max_days, d: c.weblog_default_days }) },
    { key: 'monitor', text: (c) => t('storage.t_monitor', { m: c.monitor_minute_days, h: c.monitor_hour_days }) },
    { key: 'capture', text: (c) => bytes(c.capture_bytes) },
  ] : []),
  { key: 'logs', text: (c) => t('storage.t_logs', { r: rowsText(c.log_rows), d: c.log_days }) },
])

// ---------- 清理 ----------
const cl = reactive({ open: false, rec: null, days: 90, busy: false, error: '' })
function askClean(r) { Object.assign(cl, { open: true, rec: r, days: 90, busy: false, error: '' }) }
async function doClean() {
  const r = cl.rec
  cl.busy = true
  cl.error = ''
  try {
    const path = r.src === 'router' ? '/m/router/storage/clean' : '/system/storage/clean'
    const res = await post(path, { key: r.key, before_days: cl.days })
    cl.open = false
    toast(t(r.key === 'capture' ? 'storage.cleaned_files' : 'storage.cleaned', { name: t('storage.k_' + r.key), n: res.deleted || 0 }))
    load(false)
  } catch (e) { cl.error = errText(e) } finally { cl.busy = false }
}
</script>

<style scoped>
.st-gap { margin-top: 12px; }
.st-bar { display: flex; gap: 2px; height: 28px; border-radius: var(--r-md); overflow: hidden; background: var(--surface-3); }
.st-seg { display: flex; align-items: center; justify-content: center; min-width: 4px; overflow: hidden; white-space: nowrap; color: #fff; font-size: var(--fs-12); }
.st-seg b { padding: 0 6px; overflow: hidden; text-overflow: ellipsis; font-weight: 600; }
.st-zcap { display: flex; flex-direction: column; gap: 4px; margin: 6px 0; font-size: var(--fs-12); }
.st-brk { display: block; min-width: 24px; height: 6px; border: 1px solid var(--border-strong); border-top: 0; border-radius: 0 0 4px 4px; }
.st-zoom { height: 32px; }
.st-zoom .st-seg.sm { min-width: 24px; }
.st-leg { list-style: none; margin: 14px 0 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr)); gap: 0 24px; }
.st-leg li { display: grid; grid-template-columns: 10px minmax(0, 1fr) auto; gap: 10px; align-items: baseline; padding: 8px 0; border-bottom: 1px solid var(--line); }
.st-leg i { width: 10px; height: 10px; border-radius: 3px; align-self: start; margin-top: 5px; }
.st-lt { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 8px; min-width: 0; }
.st-lt .faint { flex-basis: 100%; font-size: var(--fs-12); line-height: 1.5; }
.st-lsz { font-weight: 600; white-space: nowrap; }
.st-big { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 8px; }
.st-big > b { font-size: var(--fs-24); font-weight: 600; }
.st-meter { position: relative; margin: 14px 0 24px; }
.st-mb { display: flex; gap: 1px; height: 12px; border-radius: 6px; overflow: hidden; background: var(--surface-3); }
.st-mb span { display: block; height: 100%; }
.st-wl { position: absolute; top: -4px; bottom: -4px; width: 0; border-left: 2px dashed var(--warn); }
.st-wl em { position: absolute; top: 100%; left: 0; transform: translateX(-50%); margin-top: 2px; font-style: normal; font-size: var(--fs-11); color: var(--warn); font-family: var(--num); white-space: nowrap; }
.st-ul { display: flex; flex-wrap: wrap; gap: 6px 16px; font-size: var(--fs-12); color: var(--text-2); }
.st-ul span { display: inline-flex; align-items: center; }
.st-ul i { display: inline-block; width: 8px; height: 8px; border-radius: 2px; margin-right: 6px; }
.st-ul b { margin-left: 6px; font-weight: 600; color: var(--text); }
.st-tier { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin: 14px 0 8px; max-width: 560px; }
.st-tier > div { position: relative; display: flex; flex-direction: column; gap: 2px; min-width: 0; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--r-md); }
.st-tier b { font-size: var(--fs-14); }
.st-tier span { font-size: var(--fs-12); color: var(--text-3); }
.st-tier > div.on { border-color: var(--accent); box-shadow: inset 0 0 0 1px var(--accent); }
.st-tier > div.on b { color: var(--accent); }
.st-tier em { position: absolute; top: 8px; right: 10px; font-style: normal; font-size: var(--fs-11); color: var(--accent); }
.st-rec td.st-cur { min-width: 160px; }
.st-rec td.st-cur .meter { display: flex; margin-top: 4px; }
.st-ops { display: inline-flex; align-items: center; justify-content: flex-end; gap: 2px; }
.tbl th.st-on { color: var(--accent); }
.st-rng { display: flex; flex-direction: column; gap: 6px; margin: 0 0 12px; font-size: var(--fs-12); }
.st-rng .seg { align-self: flex-start; }
@media (max-width: 760px) {
  .st-rec td.st-cur { min-width: 0; }
  .st-rec td.st-kind { min-width: 112px; }
  .st-ops .t { display: none; }
}
</style>
