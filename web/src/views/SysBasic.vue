<template>
  <!-- 基础设置（需求文档 4.1）：设备（概况；主机名可以修改，在抽屉里改）；时间（时区、自动对时、内置 / 自定义服务器、对时间隔、立即对时、手动设置、为内网提供时间服务） -->
  <PageHeader :title="$t('menu.basic')" :hint="$t('sys.page_hint2')" />
  <Card :title="$t('sys.device')" icon="toggle">
    <KV grid :items="infoItems">
      <template #mc><span class="mono">{{ info.machine_code || '-' }}</span> <CopyButton v-if="info.machine_code" :text="info.machine_code" /></template>
      <template #hn><span class="mono">{{ info.hostname || '-' }}</span> <button type="button" class="btn link sb-hn" @click="openHost"><Icon name="edit" :size="14" /><span class="t">{{ $t('common.edit') }}</span></button></template>
    </KV>
  </Card>

  <!-- 修改主机名（只能按钮关闭） -->
  <Drawer :open="hn.open" icon="edit" :title="$t('sys.hostname_title')" :sub="$t('sys.hostname_sub')" @close="hn.open = false">
    <ZqForm class="form" @submit="saveHost">
      <div class="fld" :class="{ 'has-err': hn.tried && hostBad }">
        <label class="req" for="sb-hn">{{ $t('sys.hostname') }}</label>
        <input id="sb-hn" v-model.trim="hn.value" class="inp mono" maxlength="63" autocomplete="off" spellcheck="false" :aria-invalid="hn.tried && hostBad" @input="hn.error = ''" />
        <div class="err-t">{{ $t('errors.system.bad_hostname') }}</div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.hostname_hint') }}</span></div>
      </div>
      <Note v-if="hn.error" kind="bad">{{ hn.error }}</Note>
    </ZqForm>
    <template #footer>
      <button type="button" class="btn ghost" @click="hn.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: hn.busy }" @click="saveHost">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 酒店所在城市（基座 1.0.6，决定 2026-12-10 云端天气接口）：模块经 modkit.Weather 取天气；没选时云端按出口 IP 估算 -->
  <Card :title="$t('weather.title')" icon="sun" flush>
    <template #sub>{{ $t('weather.sub') }}</template>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('weather.city') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('weather.help') }}</span></div></div>
        <div class="ctl">
          <span v-if="wx.city">{{ cityText(wx.city) }}</span>
          <span v-else class="muted">{{ wx.weather?.city?.name ? $t('weather.guess', { c: wx.weather.city.name }) : $t('weather.none') }}</span>
          <button type="button" class="btn" @click="openPick">{{ $t('weather.pick') }}</button>
          <ConfirmButton v-if="wx.city" btn-class="btn ghost" :danger="false" :message="$t('weather.clear_msg')" :action="clearCity">{{ $t('weather.clear') }}</ConfirmButton>
        </div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('weather.now') }}</b><div v-if="wx.fetched" class="help"><span>{{ $t('weather.updated', { t: relTime(wx.fetched) }) }}</span></div></div>
        <div class="ctl">
          <span v-if="wx.weather?.now" class="num">{{ $t('weather.now_text', { text: wx.weather.now.text, temp: wx.weather.now.temp, feels: wx.weather.now.feels_like, hum: wx.weather.now.humidity }) }}</span>
          <span v-else class="muted">-</span>
          <button type="button" class="btn ghost" :class="{ busy: wx.busy }" @click="refreshWx"><Icon name="refresh" :size="14" /><span class="t">{{ $t('weather.refresh') }}</span></button>
        </div>
      </div>
      <div v-if="wx.error" class="srow"><Note :kind="wx.weather ? 'warn' : 'bad'" class="grow">{{ wx.weather ? $t('weather.stale', { e: errText(wx.error) }) : errText(wx.error) }}</Note></div>
    </div>
  </Card>

  <!-- 选择城市（只能按钮关闭） -->
  <Modal :open="pk.open" :title="$t('weather.pick')" @close="pk.open = false">
    <ZqForm class="form" @submit="searchCity">
      <div class="fld">
        <label for="sb-wq">{{ $t('weather.q') }}</label>
        <div class="sb-wq">
          <input id="sb-wq" v-model.trim="pk.q" class="inp" maxlength="32" autocomplete="off" :placeholder="$t('weather.q_ph')" />
          <button type="button" class="btn" :class="{ busy: pk.busy }" :disabled="!pk.q" @click="searchCity"><Icon name="search" :size="14" /><span class="t">{{ $t('weather.search') }}</span></button>
        </div>
      </div>
      <div v-if="pk.items.length" class="fld">
        <span class="fld-l">{{ $t('weather.pick_hint') }}</span>
        <label v-for="c in pk.items" :key="c.id" class="check-row"><input v-model="pk.sel" type="radio" class="rad" :value="c.id" />{{ cityText(c) }}</label>
      </div>
      <Note v-else-if="pk.searched && !pk.error" kind="info">{{ $t('weather.no_result') }}</Note>
      <Note v-if="pk.error" kind="bad">{{ pk.error }}</Note>
    </ZqForm>
    <template #footer>
      <button type="button" class="btn ghost" @click="pk.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: pk.saving }" :disabled="!pk.sel" @click="saveCity">{{ $t('common.save') }}</button>
    </template>
  </Modal>

  <Card :title="$t('sys.time2')" icon="clock" collapsible collapse-key="sys.basic.time" flush>
    <template #sub><span class="num">{{ $t('sys.now_at', { t: clock || '-', z: zoneShort }) }}</span><template v-if="ts.last_sync"> · {{ $t('sys.last_sync', { t: relTime(ts.last_sync) }) }}</template></template>
    <div class="srows">
      <div v-if="ts.sync_error" class="srow"><Note kind="bad" class="grow">{{ ts.sync_error }}</Note></div>
      <div class="srow">
        <div class="sl"><label for="sb-zone">{{ $t('sys.zone') }}</label></div>
        <div class="ctl"><select id="sb-zone" v-model="f.zone" class="sel"><option v-for="z in ts.zones" :key="z.name" :value="z.name">{{ z.label }}</option></select></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('sys.ntp2') }}</b></div>
        <div class="ctl"><Switch v-model="f.ntp" :label="$t('sys.ntp2')" /></div>
      </div>
      <template v-if="f.ntp">
        <div class="srow dep">
          <div class="sl">
            <b>{{ $t('sys.use_builtin') }}</b>
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ f.builtin ? ts.builtin_servers.join('、') : $t('sys.use_builtin_hint') }}</span></div>
          </div>
          <div class="ctl"><Switch v-model="f.builtin" :label="$t('sys.use_builtin')" /></div>
        </div>
        <div v-if="!f.builtin" class="srow dep top">
          <div class="sl">
            <b>{{ $t('sys.servers') }}</b>
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.servers_hint') }}</span></div>
            <div v-if="serverBad" class="err-t">{{ $t('sys.bad_server') }}</div>
            <div v-else-if="noServer" class="err-t">{{ $t('errors.system.no_ntp_server') }}</div>
          </div>
          <div class="ctl sb-servers">
            <input v-for="i in 4" :key="i" v-model.trim="f.servers[i - 1]" class="inp" :class="{ err: serverErr(f.servers[i - 1]) }" :aria-invalid="serverErr(f.servers[i - 1])"
              :placeholder="$t('sys.server_ph', { n: i })" :aria-label="$t('sys.server_ph', { n: i })" maxlength="253" @input="tried = false" />
          </div>
        </div>
        <div class="srow dep">
          <div class="sl"><label for="sb-int">{{ $t('sys.interval2') }}</label></div>
          <div class="ctl"><select id="sb-int" v-model.number="f.interval" class="sel"><option v-for="i in ts.intervals" :key="i" :value="i">{{ intervalText(i) }}</option></select></div>
        </div>
      </template>
      <div v-else class="srow dep">
        <div class="sl"><label for="sb-manual">{{ $t('sys.manual') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.manual_hint') }}</span></div></div>
        <div class="ctl">
          <input id="sb-manual" v-model="manual" type="datetime-local" step="1" class="inp" />
          <button type="button" class="btn" @click="manual = localNow()">{{ $t('sys.use_browser') }}</button>
          <ConfirmButton btn-class="btn pri" :danger="false" :disabled="!manual" :message="$t('sys.manual_confirm')" :action="setManual">{{ $t('sys.set') }}</ConfirmButton>
        </div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('sys.lan_server2') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.lan_server_hint2') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.lan_server" :label="$t('sys.lan_server2')" /></div>
      </div>
      <div v-if="f.ntp" class="srow">
        <div class="sl"><b>{{ $t('sys.sync_now') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('sys.sync_hint') }}</span></div></div>
        <div class="ctl"><button type="button" class="btn" :class="{ busy: syncing }" @click="syncNow">{{ $t('sys.sync_now') }}</button></div>
      </div>
      <div v-if="error" class="srow"><Note kind="bad" class="grow">{{ error }}</Note></div>
    </div>
  </Card>
  <SaveBar :dirty="dirty" :busy="busy" @save="save" @reset="reset" />
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { usePoll } from '../poll'
import { get, post, put } from '../api'
import { errText, t } from '../i18n'
import { duration, relTime } from '../format'
import { toast, toastError } from '../toast'
import { isIPv4 } from '../validate'
import Card from '../components/Card.vue'
import Icon from '../components/Icon.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import CopyButton from '../components/CopyButton.vue'
import Drawer from '../components/Drawer.vue'
import ZqForm from '../components/ZqForm.vue'
import KV from '../components/KV.vue'
import Modal from '../components/Modal.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import SaveBar from '../components/SaveBar.vue'
import Switch from '../components/Switch.vue'
import { useDirty } from '../dirty'

const info = ref({})
const ts = reactive({ zones: [], intervals: [], builtin_servers: [], now: 0, offset: 0, last_sync: 0, sync_error: '' })
const f = reactive({ zone: 'Asia/Shanghai', ntp: true, builtin: true, servers: ['', '', '', ''], interval: 60, lan_server: false })
const { dirty, mark, reset } = useDirty(() => f)
const error = ref('')
const busy = ref(false)
const syncing = ref(false)
const manual = ref('')
const tried = ref(false)
// 设备时间：以接口返回的时间为准，按浏览器的流逝推算（避免浏览器时间不准）
const base = reactive({ dev: 0, at: 0 })
const tick = ref(Date.now())
onMounted(() => { load(); loadWx() })
usePoll(() => { tick.value = Date.now() }, 1000, { immediate: false }) // 时钟每秒走一次，页面隐藏时暂停

const clock = computed(() => {
  if (!base.dev) return ''
  const sec = base.dev + Math.floor((tick.value - base.at) / 1000) + ts.offset
  return new Date(sec * 1000).toISOString().replace('T', ' ').slice(0, 19)
})

const infoItems = computed(() => {
  const i = info.value
  return [
    [t('sys.hostname'), i.hostname, 'hn'],
    [t('sys.version2'), i.version],
    // 上网模式和线路数写在一起：“路由模式 · 3 条线路”
    [t('sys.mode'), i.mode ? [t('sys.mode_' + i.mode), i.lines ? t('sys.n_lines', { n: i.lines }) : i.mode === 'router' ? t('sys.link_none') : ''].filter(Boolean).join(' · ') : ''],
    [t('sys.machine_code'), i.machine_code, 'mc'],
    [t('sys.uptime'), i.uptime ? duration(i.uptime) : ''],
    [t('sys.kernel'), i.kernel],
  ]
})

async function load() {
  try {
    const d = await get('/system/basic')
    info.value = d.info
    Object.assign(ts, d.time)
    Object.assign(f, { zone: d.time.zone, ntp: d.time.ntp, builtin: d.time.builtin, interval: d.time.interval, lan_server: d.time.lan_server,
      servers: [...(d.time.servers || []), '', '', '', ''].slice(0, 4) })
    mark()
    Object.assign(base, { dev: d.time.now, at: Date.now() })
  } catch (e) { toastError(e) }
}

// 时区的简称（下拉里括号中的部分，如“北京时间”），没有时用时区名
const zoneShort = computed(() => {
  const l = ts.zones.find((z) => z.name === f.zone)?.label || f.zone
  return /[（(]([^）)]+)[）)]/.exec(l)?.[1] || l
})
const intervalText = (m) => (m < 60 ? t('sys.minutes', { n: m }) : m < 1440 ? t('sys.hours', { n: m / 60 }) : t('sys.days', { n: m / 1440 }))
// 对时服务器：IPv4 或域名（后端再校验一次）
const hostRe = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$/i
const serverErr = (s) => !!s && !(isIPv4(s) || (hostRe.test(s) && !/^[\d.]+$/.test(s)))
const serverBad = computed(() => f.ntp && !f.builtin && f.servers.some(serverErr))
const noServer = computed(() => tried.value && f.ntp && !f.builtin && !f.servers.some(Boolean))

async function save() {
  error.value = ''
  tried.value = true
  if (serverBad.value || noServer.value) return
  busy.value = true
  try {
    await put('/system/time', { ...f, servers: f.servers.filter(Boolean) })
    mark()
    tried.value = false
    toast(t('common.saved'))
    load()
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
// ---------- 主机名：字母、数字、连字符，1–63 位，不能以连字符开头或结尾，不能是纯数字（后端再校验） ----------
const hn = reactive({ open: false, value: '', busy: false, error: '', tried: false })
const hostBad = computed(() => !/^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/.test(hn.value) || /^\d+$/.test(hn.value))
function openHost() { Object.assign(hn, { open: true, value: info.value.hostname || '', busy: false, error: '', tried: false }) }
async function saveHost() {
  hn.tried = true
  if (hostBad.value) return
  hn.busy = true
  hn.error = ''
  try {
    const r = await put('/system/hostname', { hostname: hn.value })
    info.value = { ...info.value, hostname: r.hostname }
    hn.open = false
    toast(t('common.saved'))
  } catch (e) { hn.error = errText(e) } finally { hn.busy = false }
}

// ---------- 酒店所在城市、天气 ----------
const wx = reactive({ city: null, weather: null, fetched: 0, stale: false, error: null, busy: false })
const cityText = (c) => [c.name, [c.adm1, c.adm2].filter((x) => x && x !== c.name).join(' · ')].filter(Boolean).join('（') + ([c.adm1, c.adm2].some((x) => x && x !== c.name) ? '）' : '')
const wxLang = () => (document.documentElement.lang || '').startsWith('en') ? 'en' : 'zh'
async function loadWx() {
  try { Object.assign(wx, await get('/system/weather?lang=' + wxLang())) } catch (e) { wx.error = e }
}
async function refreshWx() {
  wx.busy = true
  try { await post('/system/weather/refresh'); await loadWx() } catch (e) { toastError(e) } finally { wx.busy = false }
}
const pk = reactive({ open: false, q: '', items: [], sel: '', busy: false, saving: false, searched: false, error: '' })
function openPick() { Object.assign(pk, { open: true, q: '', items: [], sel: '', busy: false, saving: false, searched: false, error: '' }) }
async function searchCity() {
  if (!pk.q) return
  pk.busy = true
  pk.error = ''
  try {
    const r = await get('/system/weather/cities?lang=' + wxLang() + '&q=' + encodeURIComponent(pk.q))
    pk.items = r.items || []
    pk.sel = pk.items.length === 1 ? pk.items[0].id : ''
    pk.searched = true
  } catch (e) { pk.error = errText(e) } finally { pk.busy = false }
}
async function saveCity() {
  const c = pk.items.find((x) => x.id === pk.sel)
  if (!c) return
  pk.saving = true
  pk.error = ''
  try {
    await put('/system/weather', { city: c })
    pk.open = false
    toast(t('common.saved'))
    loadWx()
  } catch (e) { pk.error = errText(e) } finally { pk.saving = false }
}
async function clearCity() {
  try { await put('/system/weather', { city: null }); toast(t('weather.saved_none')); loadWx() } catch (e) { toastError(e) }
}

async function syncNow() {
  syncing.value = true
  try { await post('/system/time/sync'); toast(t('sys.synced')); load() } catch (e) { toastError(e); load() } finally { syncing.value = false }
}
// 浏览器当前时间换算成设备时区的本地时间（datetime-local 格式）
function localNow() {
  return new Date(Date.now() + ts.offset * 1000).toISOString().slice(0, 19)
}
async function setManual() {
  if (!manual.value) { toastError(new Error(t('errors.system.bad_time'))); return }
  const v = manual.value.replace('T', ' ')
  try {
    await post('/system/time/manual', { time: v.length === 16 ? v + ':00' : v })
    toast(t('common.saved'))
    load()
  } catch (e) { toastError(e) }
}
</script>

<style scoped>
.sb-hn { margin-left: 4px; }
.sb-wq { display: flex; gap: 8px; }
.sb-wq .inp { flex: 1; min-width: 0; }
.sb-servers { display: grid; grid-template-columns: repeat(2, minmax(0, 220px)); gap: 8px; }
.sb-servers .inp { width: 100%; }
@media (max-width: 760px) { .sb-servers { grid-template-columns: minmax(0, 1fr); width: 100%; } }
</style>
