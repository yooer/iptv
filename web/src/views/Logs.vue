<template>
  <!-- 日志中心（菜单“事件 › 告警 / 通知”“日志 › 系统 / 功能 / 用户”，每类一页，后端分页）：
       告警：类型分段（带数量）、级别筛选、级别和来源列、待处理 / 已处理、行内“标为已处理”、全部标为已读；
       通知：不需要处理的提示（升级完成、线路恢复……），按类型筛选；
       系统日志：级别分段，连续重复的折叠成“×N”；标题区“打包诊断信息”，“更多”里上传诊断包、调试日志（可选多个程序）；
       功能日志：DHCP、ARP、拨号、动态域名合在一张表（类型列下面写消息类型 / 事件 / 拨号类别 / 结果，内容是一句话）；
         选了某一类时再按它的消息类型、事件、拨号类别、更新结果筛选；
       用户日志（只有管理员）：管理员的登录记录和操作记录（谁、从哪、MAC、接口、做了什么），选“登录”时可按登录方式筛选。
       时间列显示到秒，悬停显示完整日期时间；清空只清当前选中的子类（功能日志的某一类、登录 / 修改记录），确认框写明范围。 -->
  <PageHeader :title="$t('logs.title_' + cat)" :hint="$t('logs.hint2_' + cat)">
    <template #actions>
      <ConfirmButton v-if="cat === 'alert'" btn-class="btn" :danger="false" :disabled="!unread" :message="$t('logs.read_all_confirm')" :action="() => markRead(true)">
        <Icon name="check" :size="15" />{{ $t('logs.read_all2') }}
      </ConfirmButton>
      <a v-if="cat === 'system' && isAdmin" class="btn" :href="bundleURL" download><Icon name="download" :size="15" />{{ $t('logs.pack_diag') }}</a>
      <button type="button" class="btn" :class="{ busy: exporting }" :disabled="!total" @click="exportCSV"><Icon name="download" :size="15" />{{ exporting ? $t('logs.exporting') : $t('logs.export') }}</button>
      <MoreMenu inline :items="moreItems" />
    </template>
  </PageHeader>

  <!-- 调试日志开着时的提示（系统日志页） -->
  <Note v-if="cat === 'system' && dbg.enabled" kind="warn" class="lg-note">
    {{ $t('diag.on_until', { time: datetime(dbg.until), scope: dbg.modules.length ? dbg.modules.map(progName).join('、') : $t('diag.all') }) }}
    <template #actions><ConfirmButton btn-class="btn sm" :ok-text="$t('diag.turn_off')" :message="$t('diag.off_confirm')" :action="() => setDebug(0)">{{ $t('diag.turn_off') }}</ConfirmButton></template>
  </Note>
  <Note v-if="diagID" kind="ok" class="lg-note">{{ $t('diag.uploaded', { id: diagID }) }}
    <template #actions><button type="button" class="btn sm" @click="copyDiag"><Icon name="copy" :size="14" />{{ $t('diag.copy_info') }}</button></template>
  </Note>

  <ZqList :key="cat" ref="list" class="lg-list" server :rows="rowsK" row-key="_k" :total="total" v-model:page="page" v-model:page-size="size" :store-key="'logs.' + cat" :loaded="loaded"
    :columns="columns" :selectable="cat === 'alert'" :can-pick="(e) => !e.read" :row-class="rowCls"
    :filters="segs" v-model:filter-value="seg" :placeholder="$t('logs.ph_' + cat)" empty-icon="file-text" :empty-text="$t('logs.empty')" :empty-sub="$t('logs.empty_sub')"
    @search="onSearch" @filter="onSeg" @page="load">
    <template #toolbar>
      <select v-model="f.range" class="sel lg-range" :aria-label="$t('logs.range')" @change="onRange">
        <option v-for="r in RANGES" :key="r" :value="r">{{ $t('logs.range_' + r) }}</option>
      </select>
      <DateRange v-if="f.range === 'custom'" time v-model:from="f.from" v-model:to="f.to" v-model:from-time="f.fromTime" v-model:to-time="f.toTime" @change="search" />
      <select v-if="cat === 'alert'" v-model="f.level" class="sel lg-range" :aria-label="$t('logs.cols.level')" @change="search">
        <option value="">{{ $t('logs.all_levels') }}</option>
        <option v-for="l in ['info', 'warn', 'danger']" :key="l" :value="l">{{ $t('logs.levels.' + l) }}</option>
      </select>
      <select v-if="subFilter" v-model="f.sub2" class="sel lg-range" :aria-label="subFilter.label" @change="search">
        <option value="">{{ subFilter.all }}</option>
        <option v-for="v in subFilter.values" :key="v" :value="v">{{ subFilter.text(v) }}</option>
      </select>
      <Switch v-if="cat === 'alert'" v-model="f.unread" @change="search">{{ $t('logs.pending_only') }}</Switch>
    </template>
    <!-- 勾选后的批量操作：标为已处理 -->
    <template #bulk="{ picked }">
      <ConfirmButton btn-class="btn" :danger="false" :message="$t('logs.read_selected_confirm', { n: picked.length })" :action="() => markRead(false, picked)">
        <Icon name="check" :size="14" />{{ $t('logs.mark_done') }}
      </ConfirmButton>
    </template>
    <template #cell-dot="{ row }"><span class="lg-dot" :class="{ on: !row.read }" :title="row.read ? $t('logs.done') : $t('logs.pending')" /></template>
    <template #cell-type_label="{ row }"><Chip :tone="row.level === 'danger' ? 'bad' : ''">{{ alertType(row) }}</Chip></template>
    <template #cell-status="{ row }"><StatusDot :level="row.read ? 'ok' : 'warn'">{{ row.read ? $t('logs.done') : $t('logs.pending') }}</StatusDot></template>
    <template #cell-ts="{ row }"><span :title="datetime(row.ts)">{{ logTime(row.ts) }}</span></template>
    <template #cell-level="{ row }"><StatusDot :level="LEVEL_DOT[row.level] || 'off'">{{ cell(row, 'level') }}</StatusDot></template>
    <template #cell-source="{ row }"><Chip v-if="row.source">{{ row.source }}</Chip></template>
    <template #cell-source_label="{ row }"><Chip v-if="row.source">{{ cell(row, 'source_label') }}</Chip></template>
    <template #cell-fkind="{ row }"><Chip tone="info">{{ $t('logs.fkinds.' + row.kind) }}</Chip><span v-if="fnSub(row)" class="sub2">{{ fnSub(row) }}</span></template>
    <template #cell-uaction="{ row }"><span :class="{ 'danger-t': row.kind === 'auth' && ['login_fail', 'locked'].includes(row.event) }">{{ cell(row, 'uaction') }}</span></template>
    <template #cell-who="{ row }"><b>{{ row.username || row.user || '—' }}</b></template>
    <template #cell-detail="{ row }">{{ cell(row, 'detail') }}<span v-if="row.repeat > 1" class="badge lg-rep" :title="$t('logs.repeat_tip', { n: row.repeat, first: datetime(row.first_ts), last: datetime(row.ts) })">×{{ row.repeat }}</span></template>
    <template v-if="cat === 'alert'" #ops="{ row }">
      <button v-if="!row.read" type="button" class="btn link" :title="$t('logs.mark_done')" @click="markRead(false, [row.id])"><Icon name="check" :size="14" /><span class="t">{{ $t('logs.mark_done') }}</span></button>
    </template>
  </ZqList>

  <!-- 调试日志（只能按钮关闭） -->
  <Modal :open="dbgOpen" :title="$t('diag.debug_log')" size="sm" @close="dbgOpen = false">
    <p class="faint lg-dbg-hint">{{ $t('diag.hint') }}</p>
    <div class="fld">
      <label for="lg-dbg-min">{{ $t('diag.duration') }}</label>
      <select id="lg-dbg-min" v-model.number="dbgForm.minutes" class="sel">
        <option v-for="m in [30, 120, 1440]" :key="m" :value="m">{{ $t('diag.min_' + m) }}</option>
      </select>
    </div>
    <div class="fld">
      <label>{{ $t('diag.scope') }}</label>
      <div class="lg-dbg-mods" role="group" :aria-label="$t('diag.scope')">
        <label class="check-row"><input type="checkbox" class="chk" :checked="!dbgForm.modules.length" @change="dbgForm.modules = []" />{{ $t('diag.all') }}</label>
        <label v-for="m in dbg.choices" :key="m" class="check-row"><input v-model="dbgForm.modules" type="checkbox" class="chk" :value="m" />{{ progName(m) }}</label>
      </div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('diag.scope_multi') }}</span></div>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="dbgOpen = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" @click="setDebug(dbgForm.minutes)">{{ $t('diag.turn_on') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import DateRange from '../components/DateRange.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import MoreMenu from '../components/MoreMenu.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import ZqList from '../components/ZqList.vue'
import { get, post, put } from '../api'
import { datetime, relTime } from '../format'
import { t, te, tm } from '../i18n'
import { session } from '../session'
import { toast, toastError } from '../toast'
import { loadSize } from '../pagesize'
import { actionLabel, actionsMatching, detailText } from '../auditfmt'
import { refreshUnread, unreadAlerts } from '../alerts'
import { dialMsg } from '../dialmsg'
import { alertDesc, alertType, ifaceText } from '../alertfmt'
import { downloadText, toCSV } from '../csv'

const route = useRoute()
const router = useRouter()
// 页面（路由参数）就是后端日志类型；function、user 是后端合并的几类（见 docs/api.md 日志中心）
const CATS = ['alert', 'notice', 'system', 'function', 'user']
const cat = computed(() => (CATS.includes(route.params.cat) ? route.params.cat : 'system'))
const LEVEL_DOT = { info: 'off', warn: 'warn', danger: 'fault' }
const RANGES = ['all', 'today', '7d', '30d', 'custom']
const isAdmin = computed(() => session.user?.role === 'admin')

// 各页的列 [键, 列名词条 logs.cols.*, 窄屏隐藏（sm 只在手机隐藏，md 中等宽度也隐藏）, 类名]
const COLUMNS = {
  alert: [['dot', ''], ['type_label', 'type'], ['desc', 'content', '', 'wrap lg-detail'], ['level', 'level', 'sm'], ['source_label', 'source', 'md'], ['ts', 'time', 'sm', 'num nowrap'], ['status', 'read', 'sm']],
  notice: [['type_label', 'type'], ['desc', 'content', '', 'wrap lg-detail'], ['source_label', 'source', 'md'], ['ts', 'time', 'sm', 'num nowrap']],
  system: [['ts', 'time', '', 'num nowrap'], ['level', 'level'], ['source', 'source', 'sm'], ['detail', 'content', '', 'wrap lg-detail']],
  function: [['ts', 'time', '', 'num nowrap'], ['fkind', 'type'], ['fdesc', 'content', '', 'wrap lg-detail']],
  user: [['ts', 'time', '', 'num nowrap'], ['who', 'account'], ['ip', 'from', 'sm', 'mono'], ['mac', 'mac', 'md', 'mono'], ['iface', 'iface', 'md'], ['uaction', 'op', '', 'wrap'], ['udetail', 'detail', 'md', 'wrap lg-detail']],
}
const columns = computed(() => COLUMNS[cat.value].map(([key, label, hide, cls]) => ({
  key, label: label ? t('logs.cols.' + label) : '', class: [cls || '', key === 'dot' ? 'lg-dotc' : '', hide === 'md' ? 'hide-sm' : ''].filter(Boolean).join(' '),
  hide: hide || undefined, format: (v, e) => cell(e, key), csv: key === 'dot' ? false : undefined,
})))

// 分段（带数量，数量来自后端 counts，按时间和关键字统计）
const counts = ref({})
const segs = computed(() => {
  const c = counts.value || {}
  const all = { value: 'all', label: t('list.all'), count: Object.values(c).reduce((s, n) => s + n, 0) }
  if (cat.value === 'alert') {
    // 告警类型：有记录的类型才出现，按数量从多到少
    const types = Object.entries(c).filter(([, n]) => n > 0).sort((a, b) => b[1] - a[1]).map(([k, n]) => ({ value: k, label: alertType({ type: k }), count: n }))
    return [all, ...types]
  }
  if (cat.value === 'system') return [all, ...['warn', 'danger'].map((k) => ({ value: k, label: t('logs.sys_levels.' + k), count: c[k] || 0 }))]
  if (cat.value === 'function') return [all, ...['dhcp', 'arp', 'dial', 'ddns'].map((k) => ({ value: k, label: t('logs.fkinds.' + k), count: c[k] || 0 }))]
  if (cat.value === 'user') return [all, ...['login', 'op'].map((k) => ({ value: k, label: t('logs.ukinds.' + k), count: c[k] || 0 }))]
  return []
})
const seg = ref('all')

// 二级筛选：通知按类型；功能日志选了某一类后按它的消息类型 / 事件 / 拨号类别 / 更新结果；用户日志选“登录”后按登录方式
const NOTICE_TYPES = ['line.down', 'line.up', 'loop', 'arp.conflict', 'load.cpu', 'load.mem', 'load.conns', 'load.disk', 'upgrade.failed', 'upgrade.available',
  'upgrade.done', 'upgrade.rollback', 'upgrade.staged', 'upgrade.task_done', 'upgrade.task_skipped', 'upgrade.reboot_postponed', 'module.install', 'module.uninstall', 'backup.auto', 'system.boot', 'time.jump', 'sys.crash', 'sys.crashloop', 'sys.oom', 'sys.hang', 'remote.ban', 'tls.regenerated']
const DHCP_TYPES = ['DHCPDISCOVER', 'DHCPOFFER', 'DHCPREQUEST', 'DHCPACK', 'DHCPNAK', 'DHCPRELEASE', 'DHCPINFORM', 'DHCPDECLINE']
const SUB_FILTERS = {
  notice: { param: 'type', values: NOTICE_TYPES, all: 'logs.all_types', label: 'logs.cols.type', text: (v) => alertType({ type: v }) },
  dhcp: { param: 'type', values: DHCP_TYPES, all: 'logs.all_types', label: 'logs.cols.msg_type', text: (v) => v.replace(/^DHCP/, '') },
  arp: { param: 'event', values: ['changed', 'conflict'], all: 'logs.all_events', label: 'logs.cols.event', text: (v) => tr('logs.events.', v) },
  ddns: { param: 'event', values: ['ddns_updated', 'ddns_unchanged', 'ddns_error', 'ddns_offline'], all: 'logs.all_results', label: 'logs.cols.result', text: (v) => tr('logs.events.', v) },
  dial: { param: 'type', values: ['dial', 'auth', 'dns', 'up', 'down'], all: 'logs.all_categories', label: 'logs.cols.category', text: (v) => tr('logs.dial_types.', v) },
  login: { param: 'type', values: ['web', 'web_wan', 'ssh', 'console'], all: 'logs.all_methods', label: 'logs.cols.login_method', text: (v) => tr('logs.auth_types.', v) },
}
const subFilter = computed(() => {
  const k = cat.value === 'notice' ? 'notice' : (cat.value === 'function' || cat.value === 'user') && seg.value !== 'all' ? seg.value : ''
  const x = SUB_FILTERS[k]
  return x ? { ...x, all: t(x.all), label: t(x.label) } : null
})

const list = ref(null)
const size = ref(loadSize('logs.' + cat.value))
const page = ref(1)
const items = ref([])
const total = ref(0)
const loaded = ref(false)
const exporting = ref(false)
const unread = unreadAlerts
const f = reactive({ range: 'all', from: '', to: '', fromTime: '', toTime: '', q: '', unread: false, level: '', sub2: '' })

// 系统日志：连续相同的事件由网关写入时合并（repeat 次数、first_ts 首次时间），这里只显示“×N”
const rows = computed(() => items.value)
// 合并类的 id 可能重复（来自不同的表）：键带上类型；告警的键就是 id（勾选后按 id 标为已处理）
const rowsK = computed(() => rows.value.map((e) => ({ ...e, _k: cat.value === 'alert' ? e.id : `${e.kind || cat.value}:${e.id}` })))
const rowCls = (e) => (cat.value === 'alert' && !e.read ? 'lg-unread' : '')

// ---------- 显示文字 ----------
const tr = (prefix, v) => (v && te(prefix + v) ? t(prefix + v) : v)
// 登录记录的详情：失败原因（错误码）、第二步方式按语言显示
function authDetail(d) {
  if (!d) return ''
  if (te('audit.detail.' + d)) return t('audit.detail.' + d)
  if (te('errors.' + d)) return t('errors.' + d, { minutes: 15, n: '', left: '' })
  return d
}
// 时间：今天 / 昨天 / 日期 + 时分秒（日志要分清同一分钟里的先后）；悬停显示完整日期时间
const logTime = (ts) => (ts ? `${relTime(ts)}:${String(new Date(ts * 1000).getSeconds()).padStart(2, '0')}` : '—')
// 功能日志类型列下面的一行：DHCP 消息类型、ARP 事件、拨号类别、动态域名结果
function fnSub(e) {
  switch (e.kind) {
    case 'dhcp': return String(e.type || '').replace(/^DHCP/, '')
    case 'arp': return tr('logs.events.', e.event)
    case 'dial': return tr('logs.dial_types.', e.type)
    case 'ddns': return tr('logs.events.', e.event)
    default: return ''
  }
}
const hostPart = (e) => (e.host ? t('logs.fn.host', { h: e.host }) : '')
const ifPart = (e) => (e.iface ? ' · ' + ifaceText(e.iface) : '')
// 功能日志的一句话内容
function fnDesc(e) {
  switch (e.kind) {
    case 'dhcp': {
      const k = 'logs.fn.dhcp_' + String(e.type || '').replace(/^DHCP/, '').toLowerCase()
      const s = te(k) ? t(k, { ip: e.ip || '', mac: e.mac || '', h: hostPart(e) }) : [e.type, e.ip, e.mac].filter(Boolean).join(' ') + hostPart(e)
      return s + ifPart(e) + (e.detail ? ` · ${e.detail}` : '')
    }
    case 'arp':
      return t(e.event === 'conflict' ? 'logs.fn.arp_conflict' : 'logs.fn.arp_changed', { ip: e.ip || '', a: e.old_mac || '—', b: e.mac || '—' }) + ifPart(e)
    case 'dial':
      return `${ifaceText(e.iface)}${e.iface ? '：' : ''}${dialMsg(e.detail, ifaceText)}`
    case 'ddns':
      return [e.host, tr('logs.events.', e.event)].filter(Boolean).join(' ') + (e.ip ? ` · ${e.ip}` : '') + ifPart(e) + (e.detail ? `：${e.detail}` : '')
    default: return e.detail || ''
  }
}
function cell(e, key) {
  switch (key) {
    case 'dot': return ''
    case 'ts': return logTime(e.ts)
    case 'type_label': return alertType(e)
    case 'source_label': return tr('logs.sources.', e.source)
    case 'desc': return alertDesc(e)
    case 'status': return e.read ? t('logs.done') : t('logs.pending')
    // 告警的级别：信息 / 警告 / 故障；系统日志：信息 / 警告 / 错误
    case 'level': return t((cat.value === 'alert' ? 'logs.levels.' : 'logs.sys_levels.') + e.level)
    case 'iface': return e.iface ? ifaceText(e.iface) : ''
    case 'fkind': return [t('logs.fkinds.' + e.kind), fnSub(e)].filter(Boolean).join(' · ')
    case 'fdesc': return fnDesc(e)
    case 'who': return e.username || e.user || ''
    case 'uaction': return e.kind === 'operation' ? actionLabel(e.action) : [tr('logs.events.', e.event), tr('logs.auth_types.', e.type)].filter(Boolean).join(' · ')
    case 'udetail': return e.kind === 'operation' ? detailText(e) : authDetail(e.detail)
    case 'detail': return e.detail ?? ''
    default: return e[key] ?? ''
  }
}

// ---------- 查询 ----------
// 时间：全部 / 今天 / 最近 7 天 / 最近 30 天 / 自定义（日期 + 时刻按本地时间；结束日期没填时刻时含当天）
const unix = (d, hm) => Math.floor(new Date(`${d}T${hm || '00:00'}:00`).getTime() / 1000)
function span() {
  const now = new Date()
  const day0 = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime() / 1000
  switch (f.range) {
    case 'today': return [day0, 0]
    case '7d': return [day0 - 6 * 86400, 0]
    case '30d': return [day0 - 29 * 86400, 0]
    case 'custom': return [f.from ? unix(f.from, f.fromTime) : 0, f.to ? (f.toTime ? unix(f.to, f.toTime) + 60 : unix(f.to) + 86400) : 0]
    default: return [0, 0]
  }
}
function params(limit, offset, withCounts) {
  const p = new URLSearchParams({ limit, offset })
  const [from, to] = span()
  if (from) p.set('from', from)
  if (to) p.set('to', to)
  if (f.q) p.set('q', f.q)
  if (seg.value !== 'all') {
    if (cat.value === 'alert') p.set('type', seg.value)
    else if (cat.value === 'system') p.set('level', seg.value)
    else p.set('sub', seg.value)
  }
  if (f.unread && cat.value === 'alert') p.set('unread', '1')
  if (f.level && cat.value === 'alert') p.set('level', f.level)
  if (f.sub2 && subFilter.value) p.set(subFilter.value.param, f.sub2)
  if (cat.value === 'user' && f.q) {
    const a = actionsMatching(f.q)
    if (a.length) p.set('actions', a.join(','))
  }
  if (withCounts && cat.value !== 'notice') p.set('counts', '1')
  return p
}

let seq = 0
async function load() {
  const my = ++seq
  try {
    const r = await get(`/logs/${cat.value}?${params(size.value, (page.value - 1) * size.value, true)}`)
    if (my !== seq) return
    items.value = r.items || []
    total.value = r.total || 0
    if (r.counts) counts.value = r.counts
    list.value?.clear()
  } catch (e) { if (my === seq) toastError(e) }
  if (my === seq) loaded.value = true
}
function search() {
  page.value = 1
  load()
}
const onSearch = (k) => { f.q = k.slice(0, 64); search() }
// 换分段：二级筛选跟着分段走，先清掉再查
function onSeg() { f.sub2 = ''; search() }
function onRange() { if (f.range !== 'custom') search() }

// 换页面：清空条件重新查询；旧地址 /logs/system?tab=alert、tab=operation 等跳到新页面
watch(cat, () => {
  const tab = route.query.tab
  if (tab === 'alert' || tab === 'notice') { router.replace('/logs/' + tab); return }
  if (tab === 'operation' || tab === 'auth') { router.replace('/logs/user'); return }
  if (['arp', 'dhcp', 'ddns', 'dial'].includes(tab)) { router.replace('/logs/function'); return }
  items.value = []
  total.value = 0
  counts.value = {}
  loaded.value = false
  page.value = 1
  seg.value = 'all'
  f.unread = false
  f.level = ''
  f.sub2 = ''
  size.value = loadSize('logs.' + cat.value)
  load()
}, { immediate: true })
onMounted(refreshUnread)

// ---------- “更多”菜单 ----------
const moreItems = computed(() => [
  { label: t('diag.upload'), icon: 'upload', hidden: cat.value !== 'system' || !isAdmin.value, disabled: uploading.value, confirm: t('diag.upload_confirm'), action: uploadDiag },
  { label: t('diag.debug_log') + '…', icon: 'stethoscope', hidden: cat.value !== 'system' || !isAdmin.value || dbg.enabled, action: () => { dbgOpen.value = true } },
  { sep: true },
  { label: clearTarget.value.sub ? t('logs.clear_sub', { kind: clearTarget.value.label }) : t('logs.clear'), icon: 'trash', danger: true, disabled: !total.value,
    confirm: clearTarget.value.sub ? t('logs.clear_confirm_sub', { kind: clearTarget.value.label }) : t('logs.clear_confirm_all', { kind: clearTarget.value.label }), action: clear },
])
// 清空范围：功能日志选了某一类只清这一类；用户日志选了登录 / 修改只清登录记录（auth）/ 操作记录（operation）；其他清整页这一类
// （告警的类型、系统日志的级别等筛选不影响清空范围，确认框里写“全部”）
const clearTarget = computed(() => {
  const c = cat.value, s = seg.value
  if (c === 'function' && s !== 'all') return { kind: s, sub: true, label: `${t('logs.title_function')} › ${t('logs.fkinds.' + s)}` }
  if (c === 'user' && s !== 'all') return { kind: s === 'login' ? 'auth' : 'operation', sub: true, label: `${t('logs.title_user')} › ${t('logs.ukinds.' + s)}` }
  return { kind: c, sub: false, label: t('logs.title_' + c) }
})

// ---------- 故障诊断（系统日志页、管理员） ----------
const dbg = reactive({ enabled: false, until: 0, modules: [], choices: [] })
const dbgForm = reactive({ minutes: 120, modules: [] })
// 程序名：基座、已安装模块按名称显示（后面带代码，和系统日志的“来源”对得上）
function progName(m) {
  if (m === 'core') return `${t('logs.sources.core')}（core）`
  const mod = (session.modules || []).find((x) => x.name === m)
  return mod ? `${tm(mod, mod.title)}（${m}）` : m
}
const dbgOpen = ref(false)
const uploading = ref(false)
const diagID = ref('')
const diagInfo = ref({}) // 上传返回的机器码、版本、设备名称、上传时间（Unix 秒），拼“复制诊断信息”那段文字
const bundleURL = new URL('api/system/diag/bundle', document.baseURI).href
async function loadDebug() {
  if (!isAdmin.value) return
  try { Object.assign(dbg, await get('/system/debug')) } catch { /* 忽略 */ }
}
async function setDebug(minutes) {
  try {
    await put('/system/debug', { minutes, modules: minutes ? dbgForm.modules : [] })
    toast(minutes ? t('diag.turned_on') : t('diag.turned_off'))
    dbgOpen.value = false
    loadDebug()
  } catch (e) { toastError(e) }
}
async function uploadDiag() {
  uploading.value = true
  diagID.value = ''
  try {
    const r = await post('/system/diag/upload')
    diagInfo.value = r
    diagID.value = r.id
  } finally { uploading.value = false }
}
// 复制诊断信息（发给技术支持）；剪贴板不可用（如 http 访问）时退回到选中文本复制
async function copyDiag() {
  const r = diagInfo.value
  const p2 = (n) => String(n).padStart(2, '0')
  const d = new Date((r.time || Date.now() / 1000) * 1000)
  const time = `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}`
  const text = t('diag.copy_text', { id: diagID.value, name: r.name || '-', machine: r.machine || '-', version: r.version || '-', time })
  try { await navigator.clipboard.writeText(text) } catch {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    ta.remove()
  }
  toast(t('common.copied'))
}
watch(cat, (c) => { if (c === 'system') loadDebug() }, { immediate: true })

async function clear() {
  const r = await post(`/logs/${clearTarget.value.kind}/clear`)
  toast(t('logs.cleared', { n: r.deleted }))
  page.value = 1
  load()
  refreshUnread()
}
// 标为已处理（告警的已读状态）
async function markRead(all, ids) {
  try {
    await post('/logs/alert/read', all ? { all: true } : { ids })
    load()
    refreshUnread()
  } catch (e) { toastError(e) }
}

// 导出 CSV（带 BOM，Excel 直接打开不乱码）：取当前筛选条件下的全部日志，列和文字与页面一致（时间写完整）
const MAX = 100000
async function exportCSV() {
  exporting.value = true
  try {
    const r = await get(`/logs/${cat.value}?${params(MAX, 0, false)}`)
    if (r.total > MAX) toast(t('logs.export_too_many', { n: MAX }), 'warning')
    const cols = columns.value.filter((c) => c.key !== 'dot')
    const sys = cat.value === 'system' // 系统日志多两列：次数、首次时间（合并的重复事件）
    const data = [[...cols.map((c) => c.label), ...(sys ? [t('logs.cols.repeat'), t('logs.cols.first_ts')] : [])],
      ...r.items.map((e) => [...cols.map((c) => String(c.key === 'ts' ? datetime(e.ts) : cell(e, c.key) ?? '')), ...(sys ? [String(e.repeat || 1), datetime(e.first_ts || e.ts)] : [])])]
    const d = new Date()
    const name = `zhuoqu-${cat.value}-log-${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}.csv`
    downloadText(name, toCSV(data), 'text/csv')
  } catch (e) { toastError(e) } finally { exporting.value = false }
}
</script>

<style scoped>
.lg-note { margin-bottom: var(--sp-4); }
.lg-range { width: auto; }
.lg-dbg-hint { margin: 0 0 12px; font-size: var(--fs-12); }
.lg-dbg-mods { display: flex; flex-wrap: wrap; gap: 8px 18px; }
@media (min-width: 761px) { .lg-list :deep(td.nowrap) { white-space: nowrap; } }
/* 表格在 ZqList 里：单元格、行用 :deep */
.lg-list :deep(td.lg-detail) { min-width: 240px; max-width: 640px; overflow-wrap: anywhere; }
.lg-list :deep(:is(th, td).lg-dotc) { width: 14px; padding-right: 0; }
.lg-dot { display: inline-block; width: 7px; height: 7px; border-radius: 50%; background: var(--border-strong); vertical-align: middle; }
.lg-dot.on { background: var(--accent); }
.lg-rep { margin-left: 6px; border: 0; cursor: pointer; }
.lg-rep:hover { background: var(--accent-soft); color: var(--accent); }
@media (max-width: 760px) {
  .lg-list :deep(td.lg-detail) { min-width: 0; max-width: none; }
}
</style>
