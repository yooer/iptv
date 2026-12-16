<template>
  <!-- 组播扫描：只选组播上联接口，其余自动（用户 2026-11-17 定）——先听已有的组播，再按内置的运营商常用地址段逐段试，
       端口从收到的包里认出；“高级设置”里可手填地址段、端口、同时加入数（折叠，默认不展开）。
       列出有节目的（协议、节目名、编码、码率），勾选后添加为频道；结果可导出成 TXT（名称,地址）或 M3U，
       已经是频道的也带上（用频道名和频道里的地址，用户 2026-12-01 定） -->
  <Drawer :open="open" icon="dish" size="wide" :title="mt('scan.title')" :sub="mt('scan.sub')" @close="close">
    <DrawerSection :title="mt('scan.sec_range')">
      <div class="form">
        <div class="fld">
          <label class="req" for="scan-dev">{{ mt('scan.device') }}</label>
          <select id="scan-dev" v-model="f.device" class="sel" :disabled="st.running">
            <option v-for="d in devices" :key="d" :value="d">{{ d }}</option>
          </select>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('scan.device_hint') }}</span></div>
        </div>
        <div>
          <button type="button" class="btn sm ghost" :aria-expanded="adv" @click="adv = !adv">
            <Icon :name="adv ? 'chevron-up' : 'chevron-down'" :size="14" />{{ mt('scan.advanced') }}
          </button>
        </div>
        <template v-if="adv">
          <div class="row2">
            <div class="fld">
              <label for="scan-ranges">{{ mt('scan.ranges') }}</label>
              <textarea id="scan-ranges" v-model="f.ranges" class="inp mono" rows="3" :placeholder="mt('scan.auto_ph')" :disabled="st.running" />
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('scan.ranges_hint') }}</span></div>
            </div>
            <div class="fld">
              <label for="scan-ports">{{ mt('scan.ports') }}</label>
              <input id="scan-ports" v-model.trim="f.ports" class="inp mono" :placeholder="mt('scan.auto_ph')" :disabled="st.running" />
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('scan.ports_hint') }}</span></div>
            </div>
          </div>
          <div class="fld">
            <label for="scan-conc">{{ mt('scan.concurrency') }}</label>
            <input id="scan-conc" v-model.number="f.concurrency" type="number" min="1" max="16" class="inp num" :placeholder="mt('scan.auto_ph')" :disabled="st.running" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('scan.concurrency_hint') }}</span></div>
          </div>
        </template>
        <Note v-if="error" kind="bad">{{ error }}</Note>
        <Note v-if="st.running" kind="info">{{ progressText }}
          <div class="faint">{{ mt('scan.bg_hint') }}</div></Note>
        <Note v-else-if="st.finished" :kind="st.error ? 'bad' : found ? 'ok' : 'warn'">
          {{ mt(st.stopped ? 'scan.stopped' : 'scan.finished', { done: st.done, total: st.total, found }) }}
          <div v-if="st.error" class="faint">{{ st.error }}</div>
          <div v-else-if="!found && !st.stopped && st.auto" class="faint">{{ mt('scan.none_auto') }}</div>
        </Note>
      </div>
    </DrawerSection>

    <DrawerSection v-if="st.items.length" :title="mt('scan.sec_result')">
      <ZqList ref="zl" :rows="st.items" row-key="addr" :loaded="true" store-key="iptv-scan" :columns="columns"
        :placeholder="mt('scan.search')" :filter="(r, k) => [r.addr, r.name, r.provider].some((x) => String(x || '').toLowerCase().includes(k))">
        <!-- 导出直接放两个按钮：公共“更多”菜单的浮层在抽屉下面，抽屉里点不到 -->
        <template #actions>
          <button type="button" class="btn zl-io" @click="exportAs(st.items, 'txt')"><Icon name="download" :size="15" /><span class="t">{{ mt('scan.export_txt') }}</span></button>
          <button type="button" class="btn zl-io" @click="exportAs(st.items, 'm3u')"><Icon name="download" :size="15" /><span class="t">{{ mt('scan.export_m3u') }}</span></button>
        </template>
        <template #bulk="{ rows: picked }">
          <button type="button" class="btn sm pri" :class="{ busy: adding }" :disabled="adding || !newOf(picked).length" @click="add(picked)">
            <Icon name="plus" :size="14" />{{ mt('scan.add', { n: newOf(picked).length }) }}
          </button>
          <button type="button" class="btn sm" @click="exportAs(picked, 'txt')">{{ mt('scan.export_txt') }}</button>
          <button type="button" class="btn sm" @click="exportAs(picked, 'm3u')">{{ mt('scan.export_m3u') }}</button>
        </template>
        <template #cell-addr="{ row }"><span class="mono">{{ row.addr }}</span></template>
        <template #cell-name="{ row }">
          <b v-if="row.name">{{ row.name }}</b><span v-else class="faint">—</span>
          <div v-if="row.provider" class="faint sc-sub">{{ row.provider }}</div>
        </template>
        <template #cell-state="{ row }">
          <StatusDot v-if="row.exists" level="off">{{ mt('scan.exists', { name: row.exists }) }}</StatusDot>
          <StatusDot v-else level="ok">{{ mt('scan.new') }}</StatusDot>
        </template>
      </ZqList>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('scan.add_hint') }}</span></div>
    </DrawerSection>

    <template #footer>
      <button v-if="st.running" type="button" class="btn danger start" :class="{ busy: stopping }" :disabled="stopping" @click="stop">{{ mt('scan.stop') }}</button>
      <button v-if="st.running" type="button" class="btn" :disabled="stopping" @click="stopAndClose">{{ mt('scan.stop_close') }}</button>
      <button type="button" class="btn ghost" @click="close">{{ st.running ? mt('scan.close_bg') : t('common.close') }}</button>
      <button v-if="!st.running" type="button" class="btn pri" :class="{ busy: starting }" :disabled="starting || !f.device" @click="start">
        <Icon name="search" :size="14" />{{ mt('scan.start') }}
      </button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { Drawer, DrawerSection, Icon, Note, StatusDot, ZqList, downloadText, errText, moduleApi, moduleT, rate, t, toast } from '@zq/sdk'

// devices：组播上联接口（如 eth2.85）；device：打开时预选的接口
const props = defineProps({ open: Boolean, devices: { type: Array, default: () => [] }, device: String })
const emit = defineEmits(['close', 'added'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')

const f = reactive({ device: '', ranges: '', ports: '', concurrency: '' })
const adv = ref(false) // 高级设置展开
const st = reactive({ running: false, auto: true, phase: '', block: '', total: 0, done: 0, found: 0, conc: 0, finished: 0, stopped: false, error: '', items: [] })
const error = ref('')
const starting = ref(false)
const stopping = ref(false)
const adding = ref(false)
const zl = ref(null)
const found = computed(() => st.items.filter((x) => !x.exists).length)
// 剩余时间估计：一批（同时加入 conc 个）约 1.5 秒；找到频道后段会变多，只是估计
const leftText = computed(() => {
  const sec = Math.ceil(((st.total - st.done) * 1.5) / Math.max(1, st.conc || 8))
  return sec >= 60 ? mt('scan.left_min', { n: Math.ceil(sec / 60) }) : mt('scan.left_sec', { n: sec })
})
const progressText = computed(() => {
  if (st.phase === 'listen') return mt('scan.phase_listen')
  if (st.phase === 'detail') return mt('scan.phase_detail', { found: st.found })
  return mt('scan.progress', { block: st.block || '—', done: st.done, total: st.total, found: st.found, left: leftText.value })
})

const columns = computed(() => [
  { key: 'addr', label: mt('scan.addr'), sortable: true },
  { key: 'proto', label: mt('scan.proto'), format: (_, r) => (r.url ? r.url.split(':')[0].toUpperCase() : '—'), csv: (r) => r.url },
  { key: 'name', label: mt('scan.name'), sortable: true, csv: (r) => r.name },
  { key: 'video', label: mt('scan.video'), hide: 'sm', format: (v) => v || '—' },
  { key: 'audio', label: mt('scan.audio'), hide: 'sm', format: (v) => v || '—' },
  { key: 'bitrate', label: mt('ch.bitrate'), class: 'num r', hide: 'md', format: (v) => (v ? rate(v) : '—'), sortable: 'num' },
  { key: 'state', label: mt('ch.state'), csv: (r) => (r.exists ? mt('scan.exists', { name: r.exists }) : mt('scan.new')) },
])

// 进行中每秒取一次进度；抽屉关着时不取（不在后台一直请求）
let timer = null
async function load() {
  clearTimeout(timer)
  try {
    const r = await api.get('/scan')
    Object.assign(st, r, { items: r.items || [] })
    if (r.running && !f.device) f.device = r.device
  } catch (e) { error.value = errText(e) }
  if (props.open && st.running) timer = setTimeout(load, 1000)
}
watch(() => props.open, (o) => {
  if (!o) { clearTimeout(timer); return }
  error.value = ''
  if (!st.running) f.device = props.device || f.device || props.devices[0] || ''
  load()
})
onBeforeUnmount(() => clearTimeout(timer))

async function start() {
  error.value = ''
  // 高级设置不填：自动找（地址段）、自动识别（端口）、自动（同时加入数）
  const ports = adv.value ? f.ports.split(/[\s,，]+/).filter(Boolean).map(Number) : []
  const ranges = adv.value ? f.ranges.split(/[\n,，;；]+/).map((x) => x.trim()).filter(Boolean) : []
  starting.value = true
  try {
    await api.post('/scan', { device: f.device, ranges, ports, concurrency: (adv.value && Number(f.concurrency)) || 0 })
    await load()
  } catch (e) { error.value = errText(e) } finally { starting.value = false }
}
async function stop() {
  stopping.value = true
  try { await api.del('/scan'); await load() } catch (e) { error.value = errText(e) } finally { stopping.value = false }
}
function close() {
  clearTimeout(timer)
  if (st.running) toast(mt('scan.bg_toast'), 'warn') // 关掉抽屉不会停止扫描：说清楚，免得以为停了（扫描在占上联带宽）
  emit('close')
}
async function stopAndClose() {
  await stop()
  close()
}

const newOf = (rows) => rows.filter((r) => !r.exists)

// 频道名：已经是频道的用频道名，否则用码流里的节目名，没有时用“组播 地址”；这一批里重名的后面加地址区分。
// 逗号、# 换成空格（TXT 频道表用逗号分隔名称和地址，# 开头是注释）
function namesOf(rows) {
  const used = {}
  return rows.map((r) => {
    let name = (r.exists || r.name || mt('scan.default_name', { addr: r.addr.split(':')[0] })).replace(/[,，#]/g, ' ').trim()
    if (used[name]) name += ` ${r.addr}`
    used[name] = true
    return name
  })
}

// 导出（没勾选时导出全部，勾选后导出所选）：TXT 是“名称,地址”一行一个（频道管理能直接导入），M3U 给播放器用；
// 没有地址的（不会出现）跳过
function exportAs(rows, fmt) {
  rows = rows.filter((r) => r.url)
  const names = namesOf(rows)
  const text = fmt === 'm3u'
    ? ['#EXTM3U', ...rows.flatMap((r, i) => [`#EXTINF:-1,${names[i]}`, r.url])].join('\n') + '\n'
    : rows.map((r, i) => `${names[i]},${r.url}`).join('\n') + '\n'
  downloadText(`${mt('scan.export_file')}-${st.device || f.device}.${fmt}`, text, fmt === 'm3u' ? 'audio/x-mpegurl' : 'text/plain')
}

// 添加为频道：拼成 TXT 频道表走导入（查重、自动绑定这个上联、默认常驻和极速转发）；已经是频道的不再添加
async function add(picked) {
  const rows = newOf(picked)
  const names = namesOf(rows)
  const lines = rows.map((r, i) => `${names[i]},${r.url}`)
  if (!lines.length) return
  adding.value = true
  try {
    const res = await api.post('/channels/import', { text: lines.join('\n'), bind: 'if:' + f.device, run: 'always', fast: true })
    toast(mt('scan.added', { n: res.new, skip: res.dup + res.failed }))
    // 导入结果和频道表的行一一对应：添加成功的标成“已添加”，不能再勾选
    ;(res.items || []).forEach((it, i) => { if (!it.error && !it.dup && rows[i]) rows[i].exists = names[i] })
    zl.value?.clear()
    emit('added')
  } catch (e) { error.value = errText(e) } finally { adding.value = false }
}
</script>

<style scoped>
.sc-sub { font-size: var(--fs-12); }
</style>
