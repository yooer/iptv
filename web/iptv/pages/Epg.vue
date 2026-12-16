<template>
  <!-- 节目单：标题区（立即拉取 / 添加源）、授权条、拉取设置、节目单源（可调顺序、行内启停）、频道匹配（点一行手动指定） -->
  <PageHeader :title="mt('epg.title')" :hint="mt('epg.hint')">
    <template #actions>
      <button type="button" class="btn" :disabled="!data.sources.length" @click="refresh"><Icon name="refresh" :size="15" />{{ mt('epg.refresh') }}</button>
      <button type="button" class="btn pri" :disabled="data.sources.length >= 8" @click="openSource()"><Icon name="plus" :size="15" />{{ mt('epg.add_short') }}</button>
    </template>
  </PageHeader>
  <LicenseBar :lic="lic" />

  <!-- 拉取设置 -->
  <Card :title="mt('epg.settings')" icon="settings" flush collapsible collapse-key="iptv.epg.settings">
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <label for="epg-refresh"><b>{{ mt('epg.refresh_hours') }}</b></label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('epg.refresh_help') }}</span></div>
          <div v-if="setErr.refresh" class="err-t">{{ setErr.refresh }}</div>
        </div>
        <div class="ctl"><label class="unit-inp"><input id="epg-refresh" v-model.number="f.refresh" type="number" min="1" max="48" class="inp num" /><em>{{ mt('unit.hour') }}</em></label></div>
      </div>
      <div class="srow">
        <div class="sl">
          <label for="epg-days"><b>{{ mt('epg.days') }}</b></label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('epg.days_help') }}</span></div>
          <div v-if="setErr.days" class="err-t">{{ setErr.days }}</div>
        </div>
        <div class="ctl"><label class="unit-inp"><input id="epg-days" v-model.number="f.days" type="number" min="1" max="7" class="inp num" /><em>{{ mt('unit.day') }}</em></label></div>
      </div>
      <div class="srow">
        <div class="sl">
          <b>{{ mt('epg.out_url') }}</b>
          <div><StatusDot :level="data.ready ? 'ok' : allFailed ? 'fault' : 'off'">{{ data.ready ? mt('epg.ready') : allFailed ? mt('epg.all_failed') : mt('epg.not_ready') }}</StatusDot></div>
        </div>
        <div class="ctl inl"><input class="inp mono wide" :value="epgUrl" readonly :aria-label="mt('epg.out_url')" /><CopyButton :text="epgUrl" /></div>
      </div>
    </div>
  </Card>

  <!-- 节目单源：顺序就是匹配优先级 -->
  <ZqList ref="srcList" :rows="sourceRows" :loaded="loaded" store-key="iptv-epg-src" :title="mt('epg.sources')" :sub="mt('epg.sources_sub')"
    icon="epg" collapsible collapse-key="iptv.epg.sources" :columns="srcColumns" toggle-key="enabled" name-key="url"
    :placeholder="mt('epg.src_search')" :empty-text="mt('epg.empty')" empty-icon="epg" exportable :export-name="mt('epg.sources')"
    :enable-action="(ids) => setEnabled(ids, true)" :disable-action="(ids) => setEnabled(ids, false)" :delete-action="removeSources"
    @edit="openSource">
    <template #cell-_no="{ row }">
      <span class="ep-ord">
        <span class="num">{{ row._no }}</span>
        <button type="button" class="icon-btn" :disabled="row._no === 1 || moving" :title="mt('order.up')" :aria-label="mt('order.up')" @click.stop="move(row._no - 1, -1)"><Icon name="chevron-up" :size="14" /></button>
        <button type="button" class="icon-btn" :disabled="row._no === sourceRows.length || moving" :title="mt('order.down')" :aria-label="mt('order.down')" @click.stop="move(row._no - 1, 1)"><Icon name="chevron-down" :size="14" /></button>
      </span>
    </template>
    <template #cell-url="{ row }"><span class="mono ep-url">{{ row.url }}</span></template>
    <template #cell-fetched="{ row }">
      <div>{{ row.status.fetched_at ? datetime(row.status.fetched_at) : '—' }}</div>
      <div v-if="row.status.tried_at && row.status.tried_at !== row.status.fetched_at" class="faint ep-sub">{{ mt('epg.tried_at', { time: datetime(row.status.tried_at) }) }}</div>
    </template>
    <template #cell-result="{ row }">
      <!-- 下载失败：第一行简短原因（跳到别的主机时写出来），第二行细节（不带具体 IP），全文在“详情”里；不把地址列挤窄 -->
      <div v-if="row.status.error" class="ep-res">
        <StatusDot level="fault"><span class="ep-err" :title="fetchErr(row).full">{{ fetchErr(row).head }}</span></StatusDot>
        <div v-if="fetchErr(row).via" class="faint ep-sub ep-err" :title="fetchErr(row).full">{{ fetchErr(row).via }}</div>
        <div v-if="fetchErr(row).sub" class="faint ep-sub ep-err" :title="fetchErr(row).full">{{ fetchErr(row).sub }}</div>
        <div v-if="row.status.retry_at" class="faint ep-sub">{{ retryText(row) }}</div>
        <button type="button" class="btn link ep-more" @click.stop="errDlg = fetchErr(row)">{{ mt('epg.fail_detail') }}</button>
      </div>
      <StatusDot v-else-if="row.status.fetched_at" level="ok">{{ mt('epg.ok') }}</StatusDot>
      <span v-else class="faint">{{ mt('epg.pending') }}</span>
    </template>
    <template #cell-enabled="{ row }">
      <ConfirmSwitch :model-value="row.enabled" :label="mt('epg.enabled')" :off-message="mt('epg.disable_confirm')" :action="(v) => setEnabled([row.id], v)" />
    </template>
  </ZqList>

  <!-- 频道匹配：点一行手动指定 -->
  <ZqList :rows="data.channels" :loaded="loaded" store-key="iptv-epg" :title="mt('epg.match_title', { n: matchedCount, total: data.channels.length })" :sub="mt('epg.match_sub')"
    icon="list" collapsible collapse-key="iptv.epg.match" :columns="matchColumns" :filters="matchFilters" :selectable="false"
    :placeholder="mt('epg.ch_search')" :empty-text="mt('ch.empty')"
    :filter="(c, k) => [c.name, c.group, c.match?.epg_name].some((x) => String(x || '').toLowerCase().includes(k))"
    @row-click="openMap">
    <template #cell-how="{ row }">
      <span v-if="row.epg_id === '-'" class="faint">{{ mt('epg.none_wanted') }}</span>
      <!-- 宽松匹配标出来，方便核对（用户 2026-12-08） -->
      <Badge v-else-if="row.match" :kind="row.match.how === 'manual' ? 'acc' : row.match.how === 'loose' ? 'warn' : 'ok'">{{ mt('how.' + row.match.how) }}</Badge>
      <span v-else class="warn-t">{{ mt('epg.unmatched') }}</span>
    </template>
    <template #cell-epg="{ row }">
      <template v-if="row.match">{{ row.match.epg_name }} <span class="faint">（{{ sourceNo(row.match.source) }}）</span></template>
      <span v-else class="faint">—</span>
    </template>
  </ZqList>

  <!-- 添加 / 修改节目单源 -->
  <Drawer :open="src.open" icon="epg" :title="src.id ? mt('epg.edit_title') : mt('epg.add')" :sub="src.id ? mt('epg.edit_sub') : mt('epg.add_sub')" @close="src.open = false">
    <DrawerSection v-if="src.row" :title="mt('status.sec_overview')">
      <KV :items="srcKV" label-width="96px" />
    </DrawerSection>
    <DrawerSection :title="mt('epg.sec_settings')">
      <div class="form">
        <div class="fld">
          <label class="req" for="epg-url">{{ mt('epg.url') }}</label>
          <!-- 不内置节目单地址（用户 2026-11-18 定），自己填 -->
          <input id="epg-url" v-model.trim="src.f.url" class="inp mono" placeholder="http://example.com/e.xml.gz" />
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('epg.url_hint') }}</span></div>
        </div>
        <div class="fld">
          <label for="epg-note">{{ mt('up.note') }}</label>
          <input id="epg-note" v-model.trim="src.f.note" class="inp" maxlength="32" />
        </div>
        <div class="fld swrow">
          <div><label for="epg-on">{{ mt('epg.enabled') }}</label></div>
          <Switch id="epg-on" v-model="src.f.enabled" :label="mt('epg.enabled')" />
        </div>
        <Note v-if="src.error" kind="bad">{{ src.error }}</Note>
      </div>
    </DrawerSection>
    <template #footer>
      <button v-if="src.id" type="button" class="btn danger start" @click="srcList.askDelete([src.row])"><Icon name="trash" :size="14" />{{ t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="src.open = false">{{ t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: src.busy }" :disabled="src.busy || !src.f.url" @click="saveSource">{{ t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 手动指定频道的节目单 -->
  <Drawer :open="map.open" icon="epg" size="wide" :title="mt('epg.assign_title', { name: map.name })" :sub="mt('epg.assign_sub')" @close="map.open = false">
    <div class="form">
      <div class="inl">
        <span class="search-box grow"><Icon name="search" :size="15" /><input v-model.trim="map.q" :placeholder="mt('epg.search_ph')" :aria-label="mt('epg.search_ph')" @keyup.enter="search" /></span>
        <button type="button" class="btn" @click="search">{{ mt('epg.search') }}</button>
      </div>
      <div v-if="map.list.length" class="tbl-wrap capped">
        <table class="tbl">
          <thead><tr><th>{{ mt('epg.epg_channel') }}</th><th>ID</th><th>{{ mt('epg.source') }}</th><th /></tr></thead>
          <tbody>
            <tr v-for="x in map.list" :key="x.source + x.id">
              <td>{{ x.names.join(' / ') }}</td><td class="mono faint">{{ x.id }}</td><td>{{ sourceNo(x.source) }}</td>
              <td class="r"><button type="button" class="btn sm pri" @click="assign(x.source + '/' + x.id)">{{ mt('epg.use') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <Empty v-else-if="map.searched" icon="search" small :title="mt('epg.no_result')" />
      <Note v-if="map.error" kind="bad">{{ map.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn start" @click="assign('-')">{{ mt('epg.none') }}</button>
      <button type="button" class="btn ghost" @click="map.open = false">{{ t('common.close') }}</button>
      <button type="button" class="btn pri" @click="assign('')">{{ mt('epg.auto') }}</button>
    </template>
  </Drawer>

  <SaveBar :dirty="dirty" :busy="busy" @save="saveSettings" @reset="reset" />

  <Modal :open="!!errDlg" :title="mt('epg.fail_title')" @close="errDlg = null">
    <pre class="mono ep-full">{{ errDlg?.full }}</pre>
    <template #footer>
      <CopyButton :text="errDlg?.full || ''" />
      <button type="button" class="btn" @click="errDlg = null">{{ t('common.close') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import {
  Badge, Card, ConfirmSwitch, CopyButton, Drawer, DrawerSection, Empty, Icon, KV, Modal, Note, PageHeader, SaveBar, StatusDot, Switch, ZqList,
  bytes, datetime, errText, moduleApi, moduleT, relTime, t, toast, toastError, useDirty, usePoll,
} from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const data = reactive({ settings: { refresh: 6, days: 3 }, sources: [], channels: [], ready: false })
const loaded = ref(false)
const srcList = ref(null)
const lic = ref(null)
const port = ref(5678)
const epgUrl = computed(() => `http://${location.hostname}:${port.value}/epg.xml.gz`)

// 拉取设置（保存栏提交；定时刷新不覆盖正在改的内容）
const f = reactive({ refresh: 6, days: 3 })
const { dirty, mark, reset } = useDirty(() => f)
const busy = ref(false)
const setErr = computed(() => ({
  refresh: Number.isInteger(f.refresh) && f.refresh >= 1 && f.refresh <= 48 ? '' : mt('set.range_err', { min: 1, max: 48 }),
  days: Number.isInteger(f.days) && f.days >= 1 && f.days <= 7 ? '' : mt('set.range_err', { min: 1, max: 7 }),
}))

async function load() {
  try {
    Object.assign(data, await api.get('/epg'))
    if (!dirty.value) { Object.assign(f, data.settings); mark() }
    loaded.value = true
  } catch (e) { if (!loaded.value) toastError(e) }
}
usePoll(load, 10000)
onMounted(async () => {
  try { const i = await api.get('/info'); lic.value = i.license; port.value = i.port || 5678 } catch { /* 授权条不显示，地址用默认端口 */ }
})
const reloadSoon = () => { setTimeout(load, 1500); setTimeout(load, 6000) }

// 下载失败的显示（用户 2026-12-09 定）：head 简短原因，via 被跳到别的主机时写明从哪跳过去，sub 细节（各个 IPv4 地址的原因，或“解析被污染”的说明；去掉具体 IP。网关没有 IPv6，1.3.0 起只连 IPv4），
// 各占一行（“结果”列窄，挤在一行会被截掉）；
// line 一行写全（导出、概况用），full 全文带地址和 IP（详情弹出层，可复制）
function fetchErr(row) {
  const e = row.status.error
  if (e.code !== 'iptv.epg_fetch') { const x = errText(e); return { head: x, via: '', sub: '', line: x, full: x } }
  const d = String(e.params?.detail || '')
  const via = e.params?.via || ''
  const i = d.indexOf('：')
  const reason = i > 0 ? d.slice(0, i) : d
  const rest = i > 0 ? d.slice(i + 1) : ''
  let host = ''
  try { host = new URL(row.url).hostname } catch { /* 地址不合法时不写来源主机 */ }
  const head = mt('epg.fail_head', { reason })
  const v = via ? mt('epg.fail_via', { from: host, to: via }) : ''
  const sub = rest.replace(/\d{1,3}(?:\.\d{1,3}){3}/g, '').replace(/\s*([，；、])\s*/g, '$1').replace(/、+(?=[，；]|$)/g, '').replace(/\s+/g, ' ').trim()
  return { head, via: v, sub, line: [head, v, rest].filter(Boolean).join('；'), full: [row.url, head, v, rest].filter(Boolean).join('\n') }
}
const errDlg = ref(null)

// 下载失败后自动重试（30 秒到 10 分钟一次，直到成功）：几分钟内重试；有上次下载成功的，说明还在用它
function retryText(row) {
  const st = row.status
  const min = Math.max(0, Math.ceil((st.retry_at * 1000 - Date.now()) / 60000))
  const when = min ? mt('epg.retry_in', { n: min }) : mt('epg.retry_soon')
  return st.fetched_at ? `${when}${mt('epg.using_old', { time: datetime(st.fetched_at) })}` : when
}
// 启用的源都下载失败、一次也没成功过：节目单不是“在等”，而是生成不了
const allFailed = computed(() => {
  const on = data.sources.filter((s) => s.enabled)
  return on.length > 0 && on.every((s) => s.status.error && !s.status.fetched_at)
})

const sourceNo = (id) => {
  const i = data.sources.findIndex((s) => s.id === id)
  return i < 0 ? id : mt('epg.source_n', { n: i + 1 })
}

// 节目单源：按顺序编号（顺序就是匹配优先级），上移、下移马上保存
const sourceRows = computed(() => data.sources.map((s, i) => ({ ...s, _no: i + 1 })))
const srcColumns = computed(() => [
  { key: '_no', label: mt('epg.priority'), csv: false },
  { key: 'url', label: mt('epg.url'), class: 'wrap' },
  { key: 'note', label: mt('up.note'), hide: 'sm' },
  // 上次更新（下面一行是上次尝试，和更新时间不同时才显示）
  { key: 'fetched', label: mt('epg.fetched'), hide: 'sm', csv: (r) => (r.status.fetched_at ? datetime(r.status.fetched_at) : '') },
  { key: 'tried', label: mt('epg.tried'), hide: 'all', format: (_, r) => (r.status.tried_at ? datetime(r.status.tried_at) : '—') },
  // 内容：大小 · 频道数 · 节目数
  { key: 'content', label: mt('epg.content'), hide: 'md', format: (_, r) => (r.status.size ? mt('epg.content_of', { size: bytes(r.status.size), ch: r.status.channels || 0, pg: r.status.programmes || 0 }) : '—') },
  { key: 'matched', label: mt('epg.matched_ch'), class: 'num r', format: (_, r) => r.status.matched || 0 },
  { key: 'result', label: mt('epg.result'), class: 'wrap', csv: (r) => (r.status.error ? fetchErr(r).line : r.status.fetched_at ? mt('epg.ok') : '') },
  { key: 'enabled', label: mt('epg.enabled'), csv: (r) => (r.enabled ? t('list.enabled') : t('list.disabled')) },
])
const srcKV = computed(() => {
  const r = src.row
  if (!r) return []
  return [
    [mt('epg.fetched'), r.status.fetched_at ? `${datetime(r.status.fetched_at)}（${relTime(r.status.fetched_at)}）` : '—'],
    [mt('epg.tried'), r.status.tried_at ? datetime(r.status.tried_at) : '—'],
    [mt('epg.size'), r.status.size ? bytes(r.status.size) : '—'],
    [mt('epg.channels'), r.status.channels || 0], [mt('epg.matched_ch'), r.status.matched || 0], [mt('epg.programmes'), r.status.programmes || 0],
    [mt('epg.result'), r.status.error ? fetchErr(r).line : r.status.fetched_at ? mt('epg.ok') : mt('epg.pending')],
  ]
})
const moving = ref(false)
async function move(i, d) {
  const ids = data.sources.map((s) => s.id)
  ;[ids[i], ids[i + d]] = [ids[i + d], ids[i]]
  moving.value = true
  try {
    await api.put('/epg/sources/order', { ids })
    await load()
  } catch (e) { toastError(e) } finally { moving.value = false }
}

// 频道匹配
const matchedCount = computed(() => data.channels.filter((c) => c.match).length)
const matchColumns = computed(() => [
  { key: 'no', label: mt('ch.no_short'), class: 'num', format: (v) => v || '—', sortable: 'num' },
  { key: 'name', label: mt('epg.channel'), sortable: true },
  { key: 'group', label: mt('ch.group'), hide: 'sm', format: (v) => v || '—' },
  { key: 'how', label: mt('epg.how'), csv: (c) => (c.epg_id === '-' ? mt('epg.none_wanted') : c.match ? mt('how.' + c.match.how) : mt('epg.unmatched')) },
  { key: 'epg', label: mt('epg.epg_channel'), csv: (c) => c.match?.epg_name || '' },
  { key: 'now', label: mt('epg.now'), hide: 'sm', format: (v) => v || '—' },
])
const matchFilters = computed(() => [
  { value: 'all', label: mt('status.all') },
  { value: 'none', label: mt('epg.only_none'), test: (c) => !c.match },
  { value: 'manual', label: mt('epg.only_manual'), test: (c) => c.match?.how === 'manual' },
  { value: 'loose', label: mt('epg.only_loose'), test: (c) => c.match?.how === 'loose' },
])

async function refresh() {
  try {
    await api.post('/epg/refresh')
    toast(mt('epg.refreshing'))
    reloadSoon()
  } catch (e) { toastError(e) }
}

// 节目单源
const src = reactive({ open: false, id: '', row: null, busy: false, error: '', f: {} })
function openSource(s) {
  Object.assign(src, { open: true, id: s?.id || '', row: s || null, error: '', busy: false,
    f: s ? { url: s.url, note: s.note, enabled: s.enabled } : { url: '', note: '', enabled: true } })
}
async function saveSource() {
  src.busy = true
  src.error = ''
  try {
    if (src.id) await api.put(`/epg/sources/${src.id}`, src.f)
    else await api.post('/epg/sources', src.f)
    src.open = false
    toast(mt('epg.saved'))
    reloadSoon()
  } catch (e) { src.error = errText(e) } finally { src.busy = false }
}
async function removeSources(ids) {
  await api.post('/epg/sources/delete', { ids })
  src.open = false
  toast(mt('epg.deleted'))
  reloadSoon()
}
// 批量启用 / 停用：逐个修改
async function setEnabled(ids, enabled) {
  for (const s of data.sources.filter((x) => ids.includes(x.id) && x.enabled !== enabled)) {
    await api.put(`/epg/sources/${s.id}`, { url: s.url, note: s.note, enabled })
  }
  toast(mt('epg.saved'))
  reloadSoon()
}

// 拉取设置
async function saveSettings() {
  if (setErr.value.refresh || setErr.value.days) return
  busy.value = true
  try {
    await api.put('/epg/settings', { ...f })
    mark()
    toast(mt('epg.saved'))
    reloadSoon()
  } catch (e) { toastError(e) } finally { busy.value = false }
}

// 手动指定
const map = reactive({ open: false, id: '', name: '', q: '', list: [], searched: false, error: '' })
function openMap(c) {
  Object.assign(map, { open: true, id: c.id, name: c.name, q: c.name, list: [], searched: false, error: '' })
  search()
}
async function search() {
  try {
    map.list = await api.get('/epg/search?q=' + encodeURIComponent(map.q))
    map.searched = true
  } catch (e) { map.error = errText(e) }
}
async function assign(epgId) {
  try {
    await api.put(`/channels/${map.id}/epg`, { epg_id: epgId })
    map.open = false
    toast(mt('epg.saved'))
    reloadSoon()
  } catch (e) { map.error = errText(e) }
}
</script>

<style scoped>
.ep-url { overflow-wrap: anywhere; display: inline-block; min-width: 14em; max-width: 28em; }
.ep-err { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; white-space: normal; overflow-wrap: anywhere; min-width: 12em; max-width: 26em; }
.ep-sub { font-size: var(--fs-12); }
.ep-res .ep-sub { -webkit-line-clamp: 1; min-width: 0; max-width: none; padding-left: 14px; }
.ep-more { padding-left: 14px; font-size: var(--fs-12); }
.ep-full { white-space: pre-wrap; overflow-wrap: anywhere; margin: 0; }
.ep-ord { display: inline-flex; align-items: center; gap: 2px; }
.ep-ord .num { min-width: 1.5em; }
</style>
