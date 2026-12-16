<template>
  <!-- 频道管理：标题区放“加频道、取地址”（频道列表地址、组播扫描、视频文件、导入、添加频道）；没有“更多”菜单（用户 2026-11-17 定）。
       列表工具栏一行放下：左边搜索 + 分组 / 启用 / 来源类型三个下拉（分组多了也不变长），右边分组管理、调整顺序、文本模式、导出（浅色小按钮，
       中等宽度只显示图标）。表格：运行方式写在“处理”下面一行（导出仍是单独一列），行内启动 / 重启只显示图标，让“删除”不被挤出去。
       勾选后批量操作、编辑抽屉 -->
  <PageHeader :title="mt('ch.title')" :hint="mt('ch.page_hint')">
    <template #actions>
      <button type="button" class="btn" @click="plOpen = true"><Icon name="qr" :size="15" />{{ mt('pl.title') }}</button>
      <button type="button" class="btn" @click="openScan"><Icon name="search" :size="15" />{{ mt('scan.title') }}</button>
      <button type="button" class="btn" @click="vidOpen = true"><Icon name="player-play" :size="15" />{{ mt('vid.title') }}</button>
      <button type="button" class="btn" @click="importOpen = true"><Icon name="upload" :size="15" />{{ mt('imp.title') }}</button>
      <button type="button" class="btn pri" @click="edit(null)"><Icon name="plus" :size="15" />{{ mt('ch.add') }}</button>
    </template>
  </PageHeader>
  <LicenseBar :lic="info.license" />
  <Note v-if="scanning.running" kind="info">{{ mt('scan.running_bar', { done: scanning.done, total: scanning.total }) }}
    <button type="button" class="btn sm" @click="scanOpen = true">{{ mt('scan.view') }}</button></Note>

  <ZqList ref="zl" :rows="rows" :loaded="loaded" store-key="iptv-channels" icon="channels" :columns="columns"
    :placeholder="mt('ch.search')" :empty-text="mt('ch.empty')" empty-icon="channels" :import-button="false" exportable :export-name="mt('ch.title')"
    :row-class="(c) => (c.state === 'failed' ? 'zq-row-fault' : !c.enabled ? 'zq-row-off' : '')"
    :enable-action="(ids) => batchSet(ids, { enabled: true })" :disable-action="(ids) => batchSet(ids, { enabled: false })" :delete-action="remove"
    :filter="(c, k) => c.name.toLowerCase().includes(k) || String(c.no).includes(k) || c.sources.some((x) => x.url.toLowerCase().includes(k))"
    @edit="edit">
    <template #toolbar>
      <select v-model="grp" class="sel" :aria-label="mt('ch.group')">
        <option v-for="g in groupOpts" :key="g.value" :value="g.value">{{ g.label }}</option>
      </select>
      <select v-model="onoff" class="sel" :aria-label="mt('ch.onoff')">
        <option value="">{{ mt('ch.onoff_all') }}</option>
        <option value="on">{{ t('list.enabled') }}</option>
        <option value="off">{{ t('list.disabled') }}</option>
        <option value="unlisted">{{ mt('ch.unlisted') }}</option>
      </select>
      <!-- 来源类型：筛出组播 / 单播频道后全选，批量修改里统一设线路 -->
      <select v-model="srcKind" class="sel" :aria-label="mt('ch.src_kind')">
        <option value="">{{ mt('ch.src_kind_all') }}</option>
        <option value="mc">{{ mt('ch.src_kind_mc') }}</option>
        <option value="uni">{{ mt('ch.src_kind_uni') }}</option>
        <option value="video">{{ mt('ch.src_kind_video') }}</option>
      </select>
    </template>
    <template #actions>
      <button type="button" class="btn zl-io" :title="mt('grp.title')" @click="groupsOpen = true"><Icon name="list" :size="15" /><span class="t">{{ mt('grp.title') }}</span></button>
      <button type="button" class="btn zl-io" :title="mt('order.title')" :disabled="!list.length" @click="orderOpen = true"><Icon name="arrows-up-down" :size="15" /><span class="t">{{ mt('order.title') }}</span></button>
      <button type="button" class="btn zl-io" :title="mt('text.title')" @click="textOpen = true"><Icon name="file-text" :size="15" /><span class="t">{{ mt('text.title') }}</span></button>
    </template>
    <template #bulk="{ rows: pickedRows }">
      <button type="button" class="btn sm" @click="control('start', pickedRows)"><Icon name="player-play" :size="14" />{{ mt('ch.start') }}</button>
      <button type="button" class="btn sm" @click="batchIds = pickedRows.map((c) => c.id); batchOpen = true"><Icon name="edit" :size="14" />{{ mt('ch.batch') }}</button>
      <ConfirmButton btn-class="btn sm" :danger="false" :message="mt('ch.restart_confirm', { n: pickedRows.length })" :action="() => control('restart', pickedRows)">
        <Icon name="refresh" :size="14" />{{ mt('ch.restart') }}
      </ConfirmButton>
      <ConfirmButton btn-class="btn sm" :message="mt('ch.stop_confirm', { n: pickedRows.length })" :action="() => control('stop', pickedRows)">
        {{ mt('ch.stop') }}
      </ConfirmButton>
    </template>
    <template #cell-name="{ row }">
      <span class="ch-name"><img v-if="row.logo" :src="logoUrl(row)" class="ch-logo" alt="" /><b>{{ row.name }}</b>
        <Badge v-if="row.unlisted" :title="mt('ch.listed_hint')">{{ mt('ch.unlisted') }}</Badge>
        <Badge v-if="row.replay" :title="mt('rp.mode_' + row.replay)">{{ mt('rp.badge_' + row.replay) }}</Badge></span>
    </template>
    <template #cell-source="{ row }">
      <div class="mono trunc ch-src" :title="row.sources.map((s) => s.url).join('\n')">{{ srcText(row.sources[0]?.url) }}</div>
      <div v-if="row.sources.length > 1" class="faint ch-sub">{{ mt('ch.backups_n', { n: row.sources.length - 1 }) }}</div>
    </template>
    <template #cell-mode="{ row }">
      <div>{{ modeText(row) }}</div>
      <div v-if="!row.direct" class="faint ch-sub">{{ mt('run.' + row.run) }}</div>
    </template>
    <template #cell-mc="{ row }">
      <template v-if="row.multicast">
        <span class="mono">{{ row.mc_addr_effective || '—' }}</span>
        <Badge v-if="row.mc_ifaces" kind="ok" class="ch-mcn">{{ mt('mc.ifaces_n', { n: row.mc_ifaces }) }}</Badge>
      </template>
      <span v-else class="faint">{{ mt('mc.off') }}</span>
    </template>
    <template #cell-state="{ row }">
      <StatusDot :level="stateLevel(row.state, row)" :title="stateTip(row)">{{ stateText(row.state, row) }}</StatusDot>
      <div v-if="chError(row) && row.state !== 'running'" class="danger-t ch-sub trunc" :title="chError(row)">{{ chError(row) }}</div>
    </template>
    <template #ops="{ row }">
      <!-- 直连频道网关不拉流：没有启动、重启 -->
      <button v-if="row.enabled && !row.direct && !isRunning(row)" type="button" class="btn link" :title="mt('ch.start')" @click.stop="control('start', [row])">
        <Icon name="player-play" :size="15" />
      </button>
      <ConfirmButton v-else-if="row.enabled && !row.direct" btn-class="btn link" :danger="false" :title="mt('ch.restart')" :message="mt('ch.restart_confirm', { n: 1 })" :action="() => control('restart', [row])">
        <Icon name="refresh" :size="15" />
      </ConfirmButton>
    </template>
    <template #after><div class="help ch-help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.list_hint') }}</span></div></template>
  </ZqList>

  <ChannelDrawer :open="edOpen" :channel="edLive" :info="info" :net="net" :presets="presets" :groups="groups" :next-no="nextNo" :videos="videos" :fill="edFill"
    @close="edOpen = false" @saved="reloadSoon" @delete="(c) => zl.askDelete([c])" @videos="vidOpen = true" />
  <BatchDrawer :open="batchOpen" :ids="batchIds" :groups="groups" :uplink-devs="uplinkDevs" :wans="net.wans" @close="batchOpen = false" @saved="zl.clear(); reloadSoon()" />
  <TextDrawer :open="textOpen" @close="textOpen = false" @saved="reloadSoon" />
  <ImportDrawer :open="importOpen" :uplink-devs="uplinkDevs" :wans="net.wans" :ffmpeg="info.ffmpeg.available" @close="importOpen = false" @saved="reloadSoon" />
  <GroupsDrawer :open="groupsOpen" @close="groupsOpen = false" @changed="load" />
  <PlaylistDrawer :open="plOpen" @close="plOpen = false" />
  <VideosDrawer :open="vidOpen" :make="!edOpen" @close="vidOpen = false" @changed="loadVideos" @make="makeChannel" />
  <ScanDrawer :open="scanOpen" :devices="uplinkDevs" @close="scanOpen = false" @added="reloadSoon" />
  <OrderDrawer :open="orderOpen" :channels="list" :groups="groups" @close="orderOpen = false" @changed="load" />
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { Badge, ConfirmButton, Icon, Note, PageHeader, StatusDot, ZqList, moduleApi, moduleT, t, toast, toastError, usePoll, useRoute, useRouter } from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'
import ChannelDrawer from '../components/ChannelDrawer.vue'
import BatchDrawer from '../components/BatchDrawer.vue'
import TextDrawer from '../components/TextDrawer.vue'
import ImportDrawer from '../components/ImportDrawer.vue'
import GroupsDrawer from '../components/GroupsDrawer.vue'
import OrderDrawer from '../components/OrderDrawer.vue'
import PlaylistDrawer from '../components/PlaylistDrawer.vue'
import ScanDrawer from '../components/ScanDrawer.vue'
import VideosDrawer from '../components/VideosDrawer.vue'
import { chError, isRunning, stateLevel, stateText, stateTip } from '../common.js'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const list = ref([])
const net = reactive({ uplinks: [], wans: [] })
const info = reactive({ port: 5678, license: null, ffmpeg: { available: true, x264: true } })
const loaded = ref(false)
const presets = ref([])
const zl = ref(null)

// 分组按分组管理里的顺序
const groups = ref([])
async function load() {
  try {
    const [l, g, sc] = await Promise.all([api.get('/channels'), api.get('/groups'), api.get('/scan').catch(() => null)])
    list.value = l
    groups.value = g.map((x) => x.name)
    if (sc) Object.assign(scanning, { running: sc.running, done: sc.done, total: sc.total }) // 后台还在扫描：显示提示条
    loaded.value = true
  } catch (e) { if (!loaded.value) toastError(e) }
}
// 视频文件（节目源 video://<ID> 显示成名称；频道编辑里选用）
const videos = ref([])
const vidOpen = ref(false)
async function loadVideos() {
  try { videos.value = (await api.get('/videos')).items } catch { /* 没有数据盘等：列表为空 */ }
}
onMounted(loadVideos)
function srcText(u) {
  const m = /^video:\/\/([0-9a-f]{12})$/.exec(u || '')
  if (!m) return u
  const v = videos.value.find((x) => x.id === m[1])
  return v ? mt('vid.src_of', { name: v.name }) : mt('vid.src_missing')
}
async function loadNet() {
  try {
    const [u, i, p] = await Promise.all([api.get('/uplinks'), api.get('/info'), api.get('/presets')])
    Object.assign(net, u)
    Object.assign(info, i)
    presets.value = p
  } catch { /* 下拉选项缺失不影响列表 */ }
}
usePoll(load, 10000)
onMounted(loadNet)
const reloadSoon = () => { setTimeout(load, 800); setTimeout(load, 3000) }

const uplinkDevs = computed(() => net.uplinks.flatMap((u) => u.subs.map((s) => s.dev || (s.vid ? `${u.port}.${s.vid}` : u.port))))
// 新频道默认的频道号：现在最大的号 + 1
const nextNo = computed(() => Math.max(0, ...list.value.map((c) => c.no || 0)) + 1)
const logoUrl = (c) => `/api/m/iptv/channels/${c.id}/logo?v=${c.logo_at || 0}` // 换了台标地址就变，浏览器重新取
const modeText = (c) => (c.direct ? mt('state.direct') : c.fast ? mt('ch.fast') : c.video === 'soft' ? mt('video.soft') + (c.preset ? ' ' + c.preset : '') : mt('ch.remux'))
// 工具栏三个下拉：分组（带数量）、启用状态、来源类型
const grp = ref('all')
const onoff = ref('')
// 来源类型：频道的任一节目源是这一类就算（主源组播、备源 HTTP 的两类里都有）
const srcKind = ref('')
const kindOf = (u) => (/^video:\/\//.test(u) ? 'video'
  : /^(udp|rtp):\/\/@?(22[4-9]|23\d)\./.test(u || '') ? 'mc' : 'uni')
const onoffTest = (c) => (!onoff.value ? true : onoff.value === 'unlisted' ? !!c.unlisted : (onoff.value === 'on') === !!c.enabled)
const kindRows = computed(() => list.value.filter((c) => onoffTest(c)
  && (!srcKind.value || c.sources.some((x) => kindOf(x.url) === srcKind.value))))
// 分组下拉：全部分组 + 各分组 + 未分组，数量按另两个筛选后的结果算
const grpTest = (v) => (v === 'none' ? (c) => !c.group : v.startsWith('g:') ? (c) => c.group === v.slice(2) : () => true)
const groupOpts = computed(() => {
  const n = (v) => kindRows.value.filter(grpTest(v)).length
  const opts = [{ value: 'all', label: `${mt('ch.all_groups')}（${n('all')}）` },
    ...groups.value.map((g) => ({ value: 'g:' + g, label: `${g}（${n('g:' + g)}）` }))]
  if (n('none')) opts.push({ value: 'none', label: `${mt('grp.none')}（${n('none')}）` })
  return opts
})
// 选中的分组被删掉了：回到全部
watch(groupOpts, (o) => { if (!o.some((x) => x.value === grp.value)) grp.value = 'all' })
const rows = computed(() => kindRows.value.filter(grpTest(grp.value)))
const columns = computed(() => [
  { key: 'no', label: mt('ch.no_short'), class: 'num', format: (v) => v || '—', sortable: 'num' },
  { key: 'name', label: mt('ch.name'), sortable: true },
  { key: 'group', label: mt('ch.group'), hide: 'sm', format: (v) => v || '—' },
  { key: 'source', label: mt('ch.source'), hide: 'md', csv: (c) => c.sources.map((s) => s.url).join(' ') },
  { key: 'mode', label: mt('ch.mode'), hide: 'md', format: (_, c) => modeText(c) },
  { key: 'mc', label: mt('mc.title'), hide: 'md', csv: (c) => (c.multicast ? c.mc_addr_effective || '' : '') },
  { key: 'viewers', label: mt('ch.viewers'), class: 'num r', sortable: 'num' },
  { key: 'run', label: mt('ch.run'), hide: 'all', format: (v) => mt('run.' + v) }, // 显示在“处理”下面一行，导出单独一列
  { key: 'state', label: mt('ch.state'), csv: (c) => stateText(c.state, c) },
  // 只导出：显示在频道列表（开启 / 关闭），导回时识别
  { key: 'unlisted', label: mt('ch.listed'), hide: 'all', csv: (c) => (c.unlisted ? mt('ch.off') : mt('ch.on')) },
])
// 组播扫描：没有组播上联时说明原因，并带去组播上联页
function openScan() {
  if (uplinkDevs.value.length) { scanOpen.value = true; return }
  toast(mt('scan.need_uplink'), 'warn')
  location.hash = '#/m/iptv/uplinks'
}

// 抽屉
const edOpen = ref(false)
const edRow = ref(null)
const edFill = ref(null) // 添加时预先填好的项（视频“做成频道”）
function edit(c) { edRow.value = c; edFill.value = null; edOpen.value = true }
// 别的页面（回放）点“编辑”带 ?edit=<频道 ID> 过来：读到频道列表后打开它的编辑抽屉
const route = useRoute()
const router = useRouter()
watch(loaded, (v) => {
  const id = route.query.edit
  if (!v || !id) return
  const c = list.value.find((x) => x.id === id)
  if (c) edit(c)
  router.replace({ query: {} })
}, { immediate: true })
// 视频文件“做成频道”：打开添加频道，名称和节目源已填好
function makeChannel(v) {
  vidOpen.value = false
  edRow.value = null
  edFill.value = { name: v.name.slice(0, 32), sources: [{ url: 'video://' + v.id, bind: '' }] }
  edOpen.value = true
}
// 传给抽屉的是列表里最新的这一行（状态、音频编码、组播地址跟着刷新；表单只在打开时填一次，不受影响）
const edLive = computed(() => (edRow.value && list.value.find((c) => c.id === edRow.value.id)) || edRow.value)
const batchOpen = ref(false)
const batchIds = ref([])
const textOpen = ref(false)
const importOpen = ref(false)
const groupsOpen = ref(false)
const orderOpen = ref(false)
const plOpen = ref(false)
const scanOpen = ref(false)
const scanning = reactive({ running: false, done: 0, total: 0 })

// 批量启用 / 停用（列表的批量操作条）
async function batchSet(ids, body) {
  await api.post('/channels/batch', { ids, ...body })
  toast(mt('ch.saved'))
  reloadSoon()
}
async function control(action, rows) {
  try {
    await api.post(`/channels/${action}`, { ids: rows.map((c) => c.id) })
    toast(mt('ch.done_' + action))
    reloadSoon()
  } catch (e) { toastError(e) }
}
async function remove(ids) {
  await api.post('/channels/delete', { ids })
  edOpen.value = false
  toast(mt('ch.deleted'))
  reloadSoon()
}
</script>

<style scoped>
.ch-name { display: inline-flex; align-items: center; gap: 6px; }
/* 台标统一成 2:1（台标库存的是 320×160）；垫中灰底：很多台标是给电视深色画面做的白字，浅色主题下直接放会看不见 */
.ch-logo { width: 44px; height: 22px; flex: none; object-fit: contain; border-radius: var(--r-sm); background: var(--text-3); }
.ch-src { max-width: 180px; }
.ch-sub { font-size: var(--fs-12); max-width: 180px; }
.ch-mcn { margin-left: 6px; }
.ch-help { margin-top: var(--sp-3); }
</style>
