<template>
  <!-- 运行状态（前台也能看）：标题区、授权条、统计块，页签“频道”（频道列表，点一行看详情）/“运行历史” -->
  <PageHeader :title="mt('status.title')" :hint="mt('status.hint')">
    <template #actions>
      <button type="button" class="btn" @click="plOpen = true"><Icon name="qr" :size="15" />{{ mt('pl.title') }}</button>
      <button type="button" class="btn" :disabled="!data.channels.some(isRunning)" @click="refreshThumbs(data.channels.filter(isRunning).map((c) => c.id))">
        <Icon name="refresh" :size="15" />{{ mt('thumb.refresh_all') }}
      </button>
    </template>
  </PageHeader>
  <LicenseBar :lic="data.license" />
  <!-- 前台：一行结论，回答“电视没信号是不是网关的问题” -->
  <template v-if="loaded && !staff && data.total">
    <Note v-if="!abnormalN" kind="ok">{{ mt('status.fd_ok', { n: data.running }) }}</Note>
    <Note v-else kind="bad">{{ mt('status.fd_bad', { n: abnormalN, names: abnormalNames }) }}</Note>
  </template>
  <!-- 首次使用引导：直到点过“查看地址”或“不再显示”；已经有 10 个以上频道的网关（用了一段时间、升级上来的）不显示。前台不显示 -->
  <OnboardCard v-if="loaded && staff && showOnboard && data.total < 10" :uplinks="data.uplinks" :channels="data.total"
    @playlist="plOpen = true" @done="showOnboard = false" />

  <div class="stats rich st-stats">
    <StatCard icon="tv-pulse" :value="`${data.enabled} / ${data.total}`" :label="mt('status.enabled_total')" :meta="mt('status.off_n', { n: data.total - data.enabled })" />
    <StatCard dot="ok" :value="data.running" :label="mt('status.running')" :meta="mt('status.running_meta', { n: idleN })" />
    <StatCard :dot="abnormalN ? 'fault' : 'off'" :value="abnormalN" :variant="abnormalN ? 'danger' : ''" :label="mt('status.abnormal')"
      :meta="mt('status.abnormal_meta', { failed: failedN, reconnecting: reconnectN, picture: pictureN })" />
    <StatCard icon="users" :value="data.viewers" :label="mt('status.viewers')"
      :meta="mt('status.viewers_meta', { ts: data.viewers_ts || 0, hls: data.viewers_hls || 0, mc: data.viewers_mc || 0 })" />
    <!-- 管理员和工程固定 8 格（两行各 4 个），前台固定 4 格（用户 2026-11-20 定）：
         电视盒子（装了电视播放器、每分钟报到的）一直显示，没有盒子时 0 / 0 并提示装播放器，点开看列表；
         输入、输出码率合成一格（大字输出、小字输入）；码率、内存、组播上联前台看不懂、也用不上 -->
    <template v-if="staff">
      <StatCard icon="device-tv" :value="`${data.boxes_online} / ${data.boxes}`" :label="mt('box.card')"
        :meta="data.boxes ? mt('box.card_meta', { n: data.boxes - data.boxes_online }) : mt('box.card_none')" :to="{ query: { ...route.query, boxes: '1' } }" />
      <StatCard icon="arrow-up" :value="rate(data.out_bps)" :label="mt('status.bps')" :meta="mt('status.bps_meta', { in: rate(data.in_bps) })" />
      <StatCard icon="cpu" :value="bytes(data.mem_bytes)" :label="mt('status.memory')" :meta="mt('status.memory_max', { max: bytes(data.mem_limit) })"
        :bar="data.mem_limit ? Math.round((data.mem_bytes / data.mem_limit) * 100) : 0" />
      <StatCard icon="dish" :value="data.uplinks" :label="mt('status.uplinks')" :meta="mt('status.uplinks_meta')" />
    </template>
  </div>

  <!-- 频道列表（带缩略图）和运行历史分两个页签（用户 2026-12-11 定），当前页签记在地址里（?tab=history） -->
  <Tabs v-model="tab" :items="tabs" flush />
  <div v-show="tab === 'list'">
  <ZqList :rows="data.channels" :loaded="loaded" store-key="iptv-status" icon="tv-pulse" :columns="columns" :filters="filters"
    v-model:filter-value="only" v-model:page="pg.page" v-model:page-size="pg.size" :selectable="false"
    :row-class="rowClass" :placeholder="mt('status.search')" :empty-text="mt('ch.empty')" empty-icon="tv-pulse"
    :filter="(c, k) => c.name.toLowerCase().includes(k) || String(c.no).includes(k)" @row-click="openDetail">
    <template #toolbar>
      <select v-model="group" class="sel" :aria-label="mt('ch.group')">
        <option value="">{{ mt('ch.all_groups') }}</option>
        <option v-for="g in groups" :key="g" :value="g">{{ g }}</option>
      </select>
    </template>
    <template #cell-thumb="{ row }">
      <button v-if="row.thumb_at" type="button" class="st-thumb" :class="{ 'st-stale': !isRunning(row) }"
        :title="isRunning(row) ? mt('thumb.enlarge') : mt('thumb.stale', { ago: relTime(row.thumb_at) })" @click.stop="openDetail(row)"><img :src="thumbUrl(row)" alt="" /></button>
      <span v-else class="st-ph">{{ row.direct ? mt('state.direct') : isRunning(row) ? mt('status.no_picture') : isStandby(row) ? mt('state.standby') : mt('status.not_running') }}</span>
    </template>
    <template #cell-name="{ row }"><b>{{ row.name }}</b></template>
    <template #cell-state="{ row }">
      <StatusDot :level="stateLevel(row.state, row)" :title="stateTip(row)">{{ stateText(row.state, row) }}</StatusDot>
      <div v-if="chError(row) && row.state !== 'running'" class="danger-t st-sub st-err" :title="chError(row)">{{ chError(row) }}</div>
    </template>
    <template #ops="{ row }">
      <button type="button" class="btn link" :disabled="!row.enabled" :title="mt('play.play')" @click.stop="openDetail(row, true)">
        <Icon name="player-play" :size="15" /><span class="t">{{ mt('play.play') }}</span>
      </button>
      <button type="button" class="btn link" :title="mt('status.detail')" @click.stop="openDetail(row)">
        <Icon name="info-circle" :size="15" /><span class="t">{{ mt('status.detail') }}</span>
      </button>
    </template>
    <template #cell-picture="{ row }">
      <StatusDot v-if="pictureOf(row)" :level="pictureOf(row) === 'ok' ? 'ok' : 'fault'">{{ mt('picture.' + pictureOf(row)) }}</StatusDot>
      <span v-else class="faint">—</span>
    </template>
    <template #after><div class="help st-help"><Icon name="info-circle" :size="13" /><span>{{ mt('status.list_hint') }}</span></div></template>
  </ZqList>
  </div>
  <HistoryCard v-if="tab === 'history'" />
  <PlaylistDrawer :open="plOpen" @close="plOpen = false" />
  <BoxesDrawer v-if="staff" :open="route.query.boxes === '1'" @close="router.replace({ query: { ...route.query, boxes: undefined } })" @changed="load" />

  <!-- 频道详情：概况、画面（预览播放、重新截图）、源与重连、回放（开了回放的）、播放地址、运行历史与事件、故障诊断 -->
  <Drawer :open="dt.open" icon="tv-pulse" size="wide" :title="dc ? dc.name : ''" :sub="dc ? [dc.group, isRunning(dc) ? sourceText(dc.source) : ''].filter(Boolean).join(' · ') : ''" @close="closeDetail">
    <template v-if="dc">
      <DrawerSection :title="mt('status.sec_overview')">
        <KV :items="overview" label-width="96px">
          <template #thumb><img v-if="dc.thumb_at" :src="thumbUrl(dc)" class="st-small" alt="" /><span v-else class="faint">—</span></template>
          <template #state><StatusDot :level="stateLevel(dc.state, dc)" :title="stateTip(dc)">{{ stateText(dc.state, dc) }}</StatusDot></template>
          <template #picture><StatusDot v-if="pictureOf(dc)" :level="pictureOf(dc) === 'ok' ? 'ok' : 'fault'">{{ mt('picture.' + pictureOf(dc)) }}</StatusDot><span v-else>—</span></template>
        </KV>
      </DrawerSection>
      <DrawerSection :title="mt('status.picture')">
        <PreviewPlayer v-if="play.on" :key="dc.id" :channel="dc" :port="info.port" />
        <template v-else>
          <img v-if="dc.thumb_at" :src="thumbUrl(dc)" class="st-big" alt="" />
          <Empty v-else icon="device-tv" small :title="dc.direct ? mt('state.direct') : isRunning(dc) ? mt('status.no_picture') : isStandby(dc) ? mt('state.standby') : mt('status.not_running')" :sub="isStandby(dc) ? mt('state.standby_hint') : ''" />
          <div v-if="dc.thumb_at" class="hint">{{ mt('thumb.at', { time: `${datetime(dc.thumb_at)}（${relTime(dc.thumb_at)}）` }) }}</div>
        </template>
        <div class="btns st-btns">
          <button v-if="!play.on" type="button" class="btn" :disabled="!dc.enabled" @click="startPlay"><Icon name="player-play" :size="15" />{{ mt('play.preview') }}</button>
          <button v-else type="button" class="btn" @click="stopPlay"><Icon name="x" :size="15" />{{ mt('play.stop') }}</button>
          <button type="button" class="btn" :disabled="!isRunning(dc)" @click="refreshThumbs([dc.id])"><Icon name="refresh" :size="15" />{{ mt('thumb.recapture') }}</button>
        </div>
      </DrawerSection>
      <DrawerSection :title="mt('status.sec_source')">
        <KV :items="sourceKV" label-width="96px">
          <template #error><span :class="{ 'danger-t': chError(dc) }">{{ chError(dc) || '—' }}</span></template>
        </KV>
      </DrawerSection>
      <DrawerSection v-if="staff && dc.replay" :title="mt('rp.title')"><ReplayPanel :key="dc.id" :id="dc.id" /></DrawerSection>
      <DrawerSection :title="mt('ch.play_url')">
        <div v-for="k in ['ts', 'hls']" :key="k" class="fld">
          <label>{{ mt('ch.url_' + k) }}</label>
          <div class="inl"><input class="inp mono" :value="playUrls(dc.id, info.port)[k]" readonly :aria-label="mt('ch.url_' + k)" /><CopyButton :text="playUrls(dc.id, info.port)[k]" /></div>
        </div>
        <div class="hint">{{ mt('ch.play_hint') }}</div>
      </DrawerSection>
      <DrawerSection v-if="staff" :title="mt('vw.title', { n: dc.viewers })"><ViewersPanel :id="dc.id" /></DrawerSection>
      <DrawerSection :title="mt('status.tab_insight')"><ChannelInsight :id="dc.id" /></DrawerSection>
      <DrawerSection v-if="staff" :title="mt('diag.title')"><DiagPanel :id="dc.id" /></DrawerSection>
    </template>
    <template #footer>
      <template v-if="staff && dc">
        <ConfirmButton v-if="isRunning(dc)" btn-class="btn danger start" :message="mt('ch.stop_confirm', { n: 1 })" :action="() => control('stop', dc)">
          {{ mt('ch.stop') }}
        </ConfirmButton>
        <button v-else type="button" class="btn start" :disabled="!dc.enabled" @click="control('start', dc)">{{ mt('ch.start') }}</button>
        <ConfirmButton btn-class="btn" :danger="false" :disabled="!dc.enabled" :message="mt('ch.restart_confirm', { n: 1 })" :action="() => control('restart', dc)">
          {{ mt('ch.restart') }}
        </ConfirmButton>
      </template>
      <button type="button" class="btn ghost" @click="closeDetail">{{ t('common.close') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  ConfirmButton, CopyButton, Drawer, DrawerSection, Empty, Icon, KV, Note, PageHeader, StatCard, StatusDot, Tabs, ZqList,
  bytes, datetime, durationText, loadSize, moduleApi, moduleT, rate, relTime, t, toast, toastError, usePoll, useRoute, useRouter,
} from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'
import ReplayPanel from '../components/ReplayPanel.vue'
import HistoryCard from '../components/HistoryCard.vue'
import ChannelInsight from '../components/ChannelInsight.vue'
import ViewersPanel from '../components/ViewersPanel.vue'
import DiagPanel from '../components/DiagPanel.vue'
import PreviewPlayer from '../components/PreviewPlayer.vue'
import PlaylistDrawer from '../components/PlaylistDrawer.vue'
import BoxesDrawer from '../components/BoxesDrawer.vue'
import OnboardCard, { onboardDone } from '../components/OnboardCard.vue'
import { badPicture, bindText, chError, isAbnormal, isRunning, isStandby, pictureOf, playUrls, sourceText, stateLevel, stateText, stateTip } from '../common.js'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const route = useRoute()
// 页签：频道（默认）/ 运行历史，记在地址里，刷新后保持；打开电视盒子抽屉（?boxes=1）时不丢
const tab = computed({
  get: () => (route.query.tab === 'history' ? 'history' : 'list'),
  set: (v) => router.replace({ query: { ...route.query, tab: v === 'list' ? undefined : v } }),
})
const tabs = computed(() => [
  { value: 'list', label: mt('status.tab_channels'), icon: 'tv-pulse', count: data.total },
  { value: 'history', label: mt('hist.title'), icon: 'chart-line' },
])
const router = useRouter()
const data = reactive({ license: null, boxes: 0, boxes_online: 0, total: 0, enabled: 0, running: 0, abnormal: 0, viewers: 0, viewers_ts: 0, viewers_hls: 0, viewers_mc: 0,
  in_bps: 0, out_bps: 0, mem_bytes: 0, mem_limit: 0, uplinks: 0, channels: [] })
const loaded = ref(false)
const now = ref(Math.floor(Date.now() / 1000))
const info = reactive({ port: 5678, role: '' })
const staff = computed(() => ['admin', 'engineer'].includes(info.role)) // 前台只能看：没有启停、诊断，看不到源地址
const plOpen = ref(false) // 频道列表地址抽屉
const showOnboard = ref(!onboardDone())

// 统计块的补充说明
const idleN = computed(() => data.channels.filter((c) => c.enabled && c.run === 'ondemand' && c.state === 'stopped').length)
const failedN = computed(() => data.channels.filter((c) => c.state === 'failed').length)
// 异常 = 故障 + 重连中 + 画面异常（正常运行但黑屏 / 定格），每个频道只算一次
const reconnectN = computed(() => data.channels.filter((c) => c.state === 'reconnecting').length)
const pictureN = computed(() => data.channels.filter((c) => !['reconnecting', 'failed'].includes(c.state) && badPicture(c)).length)
const abnormalN = computed(() => data.channels.filter(isAbnormal).length)
const abnormalNames = computed(() => {
  const names = data.channels.filter(isAbnormal).map((c) => c.name)
  return names.slice(0, 3).join('、') + (names.length > 3 ? mt('status.fd_more', { n: names.length }) : '')
})

// 筛选、分页（记下来，用来算“当前页显示的频道”，后端据此加快它们的缩略图）
const group = ref('')
const only = ref('all')
const pg = reactive({ page: 1, size: loadSize('iptv-status') })
const groups = computed(() => [...new Set(data.channels.map((c) => c.group).filter(Boolean))])
watch(group, () => { pg.page = 1 })
const filters = computed(() => [
  { value: 'all', label: mt('status.all') },
  { value: 'running', label: mt('status.only_running'), test: (c) => (!group.value || c.group === group.value) && c.state === 'running' && !isAbnormal(c) },
  { value: 'abnormal', label: mt('status.only_abnormal'), test: (c) => (!group.value || c.group === group.value) && isAbnormal(c) },
].map((f, i) => (i === 0 && group.value ? { ...f, test: (c) => c.group === group.value } : f)))
const focusRows = computed(() => {
  const f = filters.value.find((x) => x.value === only.value)
  const rows = f?.test ? data.channels.filter(f.test) : data.channels
  return rows.slice((pg.page - 1) * pg.size, pg.page * pg.size)
})

async function load() {
  try {
    const focus = focusRows.value.map((c) => c.id).join(',')
    Object.assign(data, await api.get('/status' + (focus ? `?focus=${focus}` : '')))
    now.value = Math.floor(Date.now() / 1000)
    loaded.value = true
  } catch (e) { if (!loaded.value) toastError(e) }
}
usePoll(load, 5000)
onMounted(async () => {
  try { Object.assign(info, await api.get('/info')) } catch { /* 播放地址用默认端口 */ }
})


const columns = computed(() => [
  { key: 'thumb', label: mt('status.picture'), csv: false },
  { key: 'no', label: mt('ch.no_short'), class: 'num', format: (v) => v || '—', sortable: 'num' },
  { key: 'name', label: mt('ch.name'), sortable: true },
  { key: 'group', label: mt('ch.group'), hide: 'sm', format: (v) => v || '—' },
  { key: 'state', label: mt('ch.state'), csv: (c) => stateText(c.state, c) },
  { key: 'source', label: mt('ch.current_source'), hide: 'md', format: (v, c) => (isRunning(c) ? sourceText(v) : '—') },
  { key: 'bitrate', label: mt('ch.bitrate'), class: 'num r', format: (v, c) => (isRunning(c) && v ? rate(v) : '—'), sortable: 'num' },
  { key: 'viewers', label: mt('ch.viewers'), class: 'num r', sortable: 'num' },
  { key: 'picture', label: mt('status.picture_state'), hide: 'sm', csv: (c) => (pictureOf(c) ? mt('picture.' + pictureOf(c)) : '') },
  { key: 'mc', label: mt('mc.title'), hide: 'md', format: (_, c) => (c.multicast ? (c.mc_ifaces ? mt('mc.ifaces_n', { n: c.mc_ifaces }) : mt('mc.idle')) : '—') },
  { key: 'reconnects', label: mt('ch.reconnects'), class: 'num r', hide: 'md', format: (v) => v || 0, sortable: 'num' },
])
// 整行着色：故障红、异常（重连、黑屏、定格）黄、没在运行灰
const rowClass = (c) => (c.state === 'failed' ? 'zq-row-fault' : isAbnormal(c) ? 'zq-row-warn' : !isRunning(c) && !isStandby(c) ? 'zq-row-off' : '')

// ---------- 缩略图 ----------
const thumbUrl = (c) => `/api/m/iptv/channels/${c.id}/thumb?t=${c.thumb_at}`
async function refreshThumbs(ids) {
  if (!ids.length) return
  try {
    const r = await api.post('/channels/thumbs/refresh', { ids })
    toast(mt('thumb.refreshing', { n: r.count }))
    setTimeout(load, 3000)
    setTimeout(load, 10000)
  } catch (e) { toastError(e) }
}

// ---------- 详情（跟着列表刷新：重新截图后自动换成新图） ----------
const dt = reactive({ open: false, id: '' })
const dc = computed(() => data.channels.find((c) => c.id === dt.id))
// play：列表上点“播放”，打开详情直接开始预览
function openDetail(c, autoPlay = false) {
  stopPlay()
  Object.assign(dt, { open: true, id: c.id })
  if (autoPlay && c.enabled) startPlay()
}
function closeDetail() { stopPlay(); dt.open = false }
const overview = computed(() => {
  const c = dc.value
  if (!c) return []
  const run = isRunning(c)
  return [
    [mt('status.thumb'), '', 'thumb'],
    [mt('ch.no_short'), c.no || '—'], [mt('ch.name'), c.name], [mt('ch.group'), c.group || '—'],
    [mt('ch.state'), '', 'state'],
    [mt('ch.current_source'), run ? sourceText(c.source) : '—'],
    [mt('ch.bitrate'), run && c.bitrate ? rate(c.bitrate) : '—'],
    [mt('ch.viewers'), mt('status.viewers_of', { n: c.viewers, ts: c.viewers_ts || 0, hls: c.viewers_hls || 0, mc: c.mc_ifaces || 0 })],
    [mt('status.picture'), '', 'picture'],
  ]
})
const sourceKV = computed(() => {
  const c = dc.value
  if (!c) return []
  const src = c.sources?.[c.source]
  return [
    staff.value && src ? [mt('ch.current_source'), `${sourceText(c.source)} · ${src.url}`] : null,
    staff.value && src ? [mt('ch.bind'), bindText(src.bind)] : null,
    [mt('ch.video_codec'), c.video_codec ? c.video_codec.toUpperCase() : '—'],
    [mt('ch.uptime'), c.since ? durationText(now.value - c.since) : '—'],
    [mt('ch.reconnects'), c.reconnects || 0],
    [mt('ch.outage'), c.outage ? durationText(c.outage) : 0],
    [mt('ch.cc_errors'), c.cc_errors || 0],
    [mt('mc.title'), c.multicast ? `${c.mc_url || ''}${c.mc_ifaces ? '（' + mt('mc.ifaces_n', { n: c.mc_ifaces }) + '）' : ''}` : mt('mc.off')],
    c.ffmpeg_restarts ? [mt('ch.ffmpeg_restarts'), c.ffmpeg_restarts] : null,
    [mt('ch.last_error'), '', 'error'],
  ]
})
async function control(action, c) {
  try {
    await api.post(`/channels/${action}`, { ids: [c.id] })
    toast(mt('ch.done_' + action))
    setTimeout(load, 800)
    setTimeout(load, 3000)
  } catch (e) { toastError(e) }
}

// ---------- 预览播放（PreviewPlayer 挂载时开始、卸载时停止） ----------
const play = reactive({ on: false })
function startPlay() { play.on = true }
function stopPlay() { play.on = false }
</script>

<style scoped>
.st-thumb { display: block; padding: 0; border: 0; background: none; cursor: zoom-in; }
.st-stale img { filter: grayscale(1); opacity: .45; } /* 没在运行：停之前截的旧图 */
.st-thumb img, .st-ph { display: block; width: 64px; height: 36px; border-radius: var(--r-sm); object-fit: cover; }
.st-ph { display: grid; place-items: center; background: var(--surface-3); color: var(--text-3); font-size: var(--fs-11); }
.st-sub { font-size: var(--fs-12); }
.st-err { max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* 8 个统计块：宽屏两行各 4 个 */
@media (min-width: 961px) { .stats.rich.st-stats { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
.st-help { margin-top: var(--sp-3); }
.st-small { width: 96px; border-radius: var(--r-sm); }
.st-big { display: block; width: 100%; border-radius: var(--r-md); background: var(--surface-3); }
.st-btns { margin-top: 10px; }
</style>
