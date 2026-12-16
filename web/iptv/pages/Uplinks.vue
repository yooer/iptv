<template>
  <!-- 组播上联：上面一排网口（标出 IPTV 上联、被路由系统或其他模块占用的），下面是所选上联网口的子接口（VLAN）列表，逐个修改。
       路由系统正在用的网口（如基于 VLAN 混合模式的外网口）也能添加上联：和路由系统共用，只能建带 VLAN 的接口 -->
  <PageHeader :title="mt('up.title')" :hint="mt('up.hint')">
    <template #actions>
      <button type="button" class="btn pri" :disabled="!addPorts.length" :title="addPorts.length ? '' : mt('up.no_free_port')" @click="openUplink()"><Icon name="plus" :size="15" />{{ mt('up.add') }}</button>
    </template>
  </PageHeader>
  <LicenseBar :lic="lic" />
  <Note v-if="scanning.running" kind="info">{{ mt('scan.running_bar', { done: scanning.done, total: scanning.total }) }}
    <button type="button" class="btn sm" @click="openScan(scanning.device)">{{ mt('scan.view') }}</button></Note>
  <Note v-if="loaded && !data.router" kind="warn">{{ mt('up.router_offline') }}</Note>
  <Note v-else-if="loaded && data.ports.length && !addPorts.length" kind="info">{{ mt('up.no_free_port') }}</Note>
  <!-- 上联接口交给路由系统建（模块专用接口）；IPTV 1.4.0 起路由系统太旧时组播上联不生效，提示升级 -->
  <Note v-if="loaded && data.router && data.iface_err" kind="bad">{{ mt('up.iface_err', { err: data.iface_err }) }}</Note>
  <Note v-else-if="loaded && data.router && !data.ifaces_ok" kind="bad">{{ mt('up.need_router_ifaces') }}</Note>
  <Note v-else-if="loaded && data.managed && data.uplinks.length" kind="info">{{ mt('up.managed') }}</Note>

  <!-- 网口 -->
  <div v-if="data.ports.length" class="card up-ports">
    <NicStrip :per-view="6" :m-per-view="3">
      <NicPort v-for="p in data.ports" :key="p.name" :name="p.name" :link="p.link" :speed="p.speed" :selected="p.name === cur"
        :role="roleText(p)" :role-kind="roleKind(p)" :tone="hasUplink(p) ? 'biz' : ''" :down-text="mt('up.unlinked')" @click="pickPort(p)" />
    </NicStrip>
    <div class="hint up-hint">{{ selPort ? portSub(selPort) : mt('up.ports_hint') }}</div>
  </div>

  <Empty v-if="loaded && !data.uplinks.length" icon="dish" :title="mt('up.empty')" :sub="mt('up.empty_sub')">
    <button type="button" class="btn pri" :disabled="!addPorts.length" @click="openUplink()"><Icon name="plus" :size="15" />{{ mt('up.add') }}</button>
  </Empty>

  <!-- 全部上联：所有网口和它们的接口一屏看到（网口条为空时也能选到每个上联）；点一行看它的子接口，可多选删除 -->
  <ZqList v-if="data.uplinks.length" :rows="data.uplinks" :loaded="loaded" store-key="iptv-uplinks" icon="dish" :title="mt('up.all_title')"
    :sub="mt('up.all_sub')" collapsible collapse-key="iptv.up.all" :columns="upColumns" name-key="port" :placeholder="mt('up.search')"
    :delete-action="removeUplinks" :delete-message="(n, rows) => mt('up.delete_confirm', { port: rows.map((r) => r.port).join('、') })"
    :filter="(u, k) => [u.port, u.note, ...u.subs.flatMap((x) => [devOf(u, x), String(x.vid), st(u, x).ip, st(u, x).mac])].some((v) => String(v || '').toLowerCase().includes(k))"
    @row-click="(u) => (cur = u.port)">
    <!-- 点一行只切换下面显示的子接口；修改上联用行内按钮（同时绑 @edit 时点行会打开修改抽屉，和说明对不上） -->
    <template #ops="{ row }">
      <button type="button" class="btn link" :title="t('common.edit')" @click.stop="openUplink(row)">
        <Icon name="edit" :size="15" /><span class="t">{{ t('common.edit') }}</span>
      </button>
    </template>
    <template #cell-port="{ row }"><b class="mono">{{ row.port }}</b><div v-if="row.shared" class="faint">{{ mt('up.shared_with', { by: usedBy(row.port) }) }}</div></template>
    <template #cell-subs="{ row }">
      <div class="up-subs">
        <div v-for="x in row.subs" :key="x.id || x.vid" class="up-sub">
          <StatusDot :level="stateOf(x, st(row, x))[1]"><span class="mono">{{ devOf(row, x) }}</span></StatusDot>
          <span class="muted">{{ x.vid ? 'VLAN ' + x.vid : mt('up.untagged') }} · {{ mt('up.proto_' + x.proto) }} · IGMP {{ mt('up.igmp_' + x.igmp) }}</span>
          <span v-if="st(row, x).ip" class="mono">{{ st(row, x).ip }}/{{ maskBits(st(row, x).mask) }}<span v-if="st(row, x).gateway" class="faint"> → {{ st(row, x).gateway }}</span></span>
          <span v-if="stateOf(x, st(row, x))[1] !== 'ok'" :class="stateOf(x, st(row, x))[1] === 'fault' ? 'danger-t' : 'warn-t'" :title="stateOf(x, st(row, x))[2]">{{ stateOf(x, st(row, x))[0] }}</span>
        </div>
      </div>
    </template>
    <template #cell-link="{ row }">
      <Badge :kind="anyLink(row) ? 'ok' : 'line'">{{ anyLink(row) ? mt('up.linked') : mt('up.unlinked') }}</Badge>
    </template>
  </ZqList>

  <!-- 所选上联的子接口 -->
  <ZqList v-if="selUplink" ref="subList" :rows="subRows" row-key="_k" :loaded="loaded" store-key="iptv-up-subs" icon="dish"
    collapsible collapse-key="iptv.up.subs" :title="mt('up.subs_of', { port: selUplink.port })" :sub="mt('up.subs_sub')"
    :columns="columns" name-key="_name" :placeholder="mt('up.sub_search')" :add-label="mt('up.add_sub')" exportable :export-name="mt('up.subs_of', { port: selUplink.port })"
    :delete-action="removeSubs" :can-delete="() => selUplink.subs.length > 1" @add="openSub()" @edit="openSub">
    <template #title-actions>
      <button type="button" class="btn sm" @click="openScan(subRows[0]?._k)"><Icon name="search" :size="14" />{{ mt('scan.title') }}</button>
      <button type="button" class="btn sm" @click="openUplink(selUplink)"><Icon name="edit" :size="14" />{{ mt('up.edit_uplink') }}</button>
      <ConfirmButton btn-class="btn sm danger" :message="mt('up.delete_confirm', { port: selUplink.port })" :action="removeUplink">
        <Icon name="trash" :size="14" />{{ mt('up.delete_uplink') }}
      </ConfirmButton>
    </template>
    <template #cell-vid="{ row }"><b class="num">{{ row.vid || mt('up.untagged') }}</b></template>
    <!-- 接口名下面一行小字是当前 MAC（单独一列在 1440 宽放不下操作列；导出时 MAC 仍是单独一列） -->
    <template #cell-dev="{ row }"><span class="mono">{{ row._k }}</span>
      <div v-if="row._st.mac" class="faint mono">{{ row._st.mac }}<span v-if="row.mac"> · {{ mt('up.mac_set') }}</span></div></template>
    <!-- 网关放在地址下面一行（和接口名、MAC 一样两行显示，1440 宽整张表放得下） -->
    <template #cell-addr="{ row }"><span class="mono">{{ row._addr || '—' }}</span><div v-if="row._st.gateway" class="faint mono">→ {{ row._st.gateway }}</div></template>
    <!-- 状态文字可能很长（如“启动 DHCP 获取地址失败：…”），限宽换行，免得把表格撑出卡片、挤掉操作列（RC1 回归 1440 宽发现）；系统原文在鼠标提示 -->
    <template #cell-state="{ row }"><StatusDot class="up-st" :level="row._level" :title="row._st.error || row._state">{{ row._state }}</StatusDot></template>
    <template #ops="{ row }">
      <button type="button" class="btn link" :title="mt('scan.title')" @click.stop="openScan(row._k)"><Icon name="search" :size="15" /><span class="t">{{ mt('scan.short') }}</span></button>
    </template>
  </ZqList>
  <ScanDrawer :open="scan.open" :devices="allDevs" :device="scan.dev" @close="scan.open = false" />

  <!-- 添加上联 / 修改上联（网口、备注；添加时一并设置第一个子接口） -->
  <Drawer :open="up.open" icon="dish" :title="up.id ? mt('up.edit_title', { port: up.id }) : mt('up.add')" :sub="mt('up.port_hint')" @close="up.open = false">
    <ZqForm ref="upForm" class="form" @submit="saveUplink">
      <DrawerSection :title="mt('up.sec_port')">
        <div class="row2">
          <div class="fld">
            <label class="req" for="up-port">{{ mt('up.port') }}</label>
            <select id="up-port" v-model="up.port" class="sel" :disabled="!!up.id">
              <option v-if="up.id" :value="up.id">{{ up.id }}</option>
              <option v-for="p in addPorts" :key="p.name" :value="p.name">{{ portSub(p) }}</option>
            </select>
            <div v-if="!up.id" class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('up.port_pick_hint', { busy: busyPorts }) }}</span></div>
          </div>
          <div class="fld">
            <label for="up-note">{{ mt('up.note') }}</label>
            <input id="up-note" v-model.trim="up.note" class="inp" maxlength="32" />
          </div>
        </div>
      </DrawerSection>
      <Note v-if="upShared" kind="info">{{ mt('up.shared_note', { by: usedBy(up.port) }) }}</Note>
      <DrawerSection v-if="!up.id" :title="mt('up.sec_first_sub')"><SubFields :s="up.sub" pre="new-" :need-vlan="upShared" /></DrawerSection>
      <Note v-if="up.error" kind="bad">{{ up.error }}</Note>
    </ZqForm>
    <template #footer>
      <button type="button" class="btn ghost" @click="up.open = false">{{ t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: up.busy }" :disabled="up.busy" @click="saveUplink">{{ t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 添加 / 修改子接口 -->
  <Drawer :open="sub.open" icon="dish" :title="sub.idx >= 0 ? sub.row._name : mt('up.add_sub')" :sub="mt('up.sub_drawer_sub')" @close="sub.open = false">
    <ZqForm ref="subForm" class="form" @submit="saveSub">
      <DrawerSection v-if="sub.idx >= 0" :title="mt('status.sec_overview')"><KV :items="sub.kv" label-width="96px" /></DrawerSection>
      <DrawerSection :title="mt('up.sec_edit')"><SubFields :s="sub.f" :need-vlan="!!selUplink?.shared" /></DrawerSection>
      <Note v-if="sub.error" kind="bad">{{ sub.error }}</Note>
    </ZqForm>
    <template #footer>
      <button v-if="sub.idx >= 0" type="button" class="btn danger start" :disabled="selUplink && selUplink.subs.length < 2" @click="subList.askDelete([sub.row])"><Icon name="trash" :size="14" />{{ t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="sub.open = false">{{ t('common.cancel') }}</button>
      <!-- 改已有的子接口会重新配置这个接口，上面的组播频道会中断：二次确认 -->
      <ConfirmButton v-if="subChanged" btn-class="btn pri" :danger="false" :disabled="sub.busy" :message="mt('up.sub_confirm', { dev: sub.row._k })" :action="saveSub">
        {{ t('common.save') }}
      </ConfirmButton>
      <button v-else type="button" class="btn pri" :class="{ busy: sub.busy }" :disabled="sub.busy" @click="saveSub">{{ t('common.save') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  Badge, ConfirmButton, Drawer, DrawerSection, Empty, Icon, KV, NicPort, NicStrip, Note, PageHeader, StatusDot, ZqForm, ZqList,
  errText, isMAC, moduleApi, moduleT, normMAC, t, toast, toastError, usePoll,
} from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'
import SubFields from '../components/SubFields.vue'
import ScanDrawer from '../components/ScanDrawer.vue'
import { macBad } from '../common.js'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const data = reactive({ uplinks: [], ports: [], wans: [], router: true, share_ok: false, ifaces_ok: true, managed: false, iface_err: '' })
const loaded = ref(false)
const lic = ref(null)
const subList = ref(null)

async function load() {
  try {
    const [u, sc] = await Promise.all([api.get('/uplinks'), api.get('/scan').catch(() => null)])
    Object.assign(data, u)
    if (sc) Object.assign(scanning, { running: sc.running, done: sc.done, total: sc.total, device: sc.device }) // 后台还在扫描：显示提示条
    loaded.value = true
  } catch (e) { if (!loaded.value) toastError(e) }
}
usePoll(load, 5000)
onMounted(async () => {
  try { lic.value = (await api.get('/info')).license } catch { /* 授权条不显示 */ }
})

const dev = (port, vid) => (vid ? `${port}.${vid}` : port)
// 接口的设备名：后端分配的（同一 VLAN 再加的接口是 iptv<编号>），旧数据没有时按 VID 推出
const devOf = (u, x) => x.dev || dev(u.port, x.vid)
const isExtra = (u, x) => devOf(u, x) !== dev(u.port, x.vid)
// 已经是 IPTV 上联的网口（独占的 used 为 iptv；共用的 used 仍是路由接口名）
const hasUplink = (p) => data.uplinks.some((u) => u.port === p.name)
// 能添加上联的网口：空闲的，或路由系统正在用、还没有 IPTV 上联的（共用，只能建 VLAN 接口）
// 路由系统 0.2.24 之前不放行只占 VLAN 的接口（share_ok 为 false），不能共用
const canShare = (p) => p.router && data.share_ok
const addPorts = computed(() => data.ports.filter((p) => !hasUplink(p) && (!p.used || canShare(p))))
const usedBy = (port) => ifaceLabel(data.ports.find((p) => p.name === port)?.used || '')
// 网口的用途：IPTV 上联 / 路由的外网、内网 / 其他模块 / 空闲
const ifaceLabel = (n) => n.replace(/^wan_?(\d*)$/, (_, d) => 'WAN' + (d || 1)).replace(/^lan_?(\d*)$/, (_, d) => 'LAN' + (d || 1))
const roleText = (p) => (p.used === 'iptv' ? mt('up.role_iptv') : hasUplink(p) ? `${ifaceLabel(p.used)} + IPTV` : p.used ? ifaceLabel(p.used) : mt('up.role_free'))
const roleKind = (p) => (p.used === 'iptv' ? 'biz' : /^wan/.test(p.used) ? 'wan' : /^lan/.test(p.used) ? 'lan' : p.used ? 'biz' : 'line')
function portSub(p) {
  // 速率读不到（如虚拟网卡）时只写“已连接”
  const speed = !p.link ? mt('up.unlinked') : p.speed > 0 ? mt('up.linked_speed', { speed: p.speed >= 1000 ? p.speed / 1000 + 'G' : p.speed + 'M' }) : mt('up.linked')
  if (p.used === 'iptv') return `${p.name} · ${speed} · ${mt('up.used_iptv')}`
  if (hasUplink(p)) return `${p.name} · ${speed} · ${mt('up.used_shared', { by: ifaceLabel(p.used) })}`
  if (canShare(p)) return `${p.name} · ${speed} · ${mt('up.can_share', { by: ifaceLabel(p.used) })}`
  if (p.router) return `${p.name} · ${speed} · ${ifaceLabel(p.used)} · ${mt('up.share_need_router')}`
  if (p.used) return `${p.name} · ${speed} · ${mt('up.used_other', { by: ifaceLabel(p.used) })}`
  return `${p.name} · ${speed} · ${mt('up.free_hint')}`
}

// 组播扫描（所有上联接口可选，打开时预选点的那个）
const allDevs = computed(() => data.uplinks.flatMap((u) => u.subs.map((x) => devOf(u, x))))
const scan = reactive({ open: false, dev: '' })
const scanning = reactive({ running: false, done: 0, total: 0, device: '' })
function openScan(d) { Object.assign(scan, { open: true, dev: d || allDevs.value[0] || '' }) }

// 被占用的网口（添加上联时提示）
const busyPorts = computed(() => data.ports.filter((p) => p.used && !canShare(p)).map((p) => `${p.name}（${p.used === 'iptv' ? mt('up.role_iptv') : ifaceLabel(p.used)}）`).join('、') || '—')

// 全部上联
const anyLink = (u) => u.status.some((x) => x.link)
const upColumns = computed(() => [
  { key: 'port', label: mt('up.port') },
  { key: 'subs', label: mt('up.subs'), class: 'wrap', csv: (u) => u.subs.map((x) => devOf(u, x)).join(' ') },
  { key: 'link', label: mt('up.link'), csv: (u) => (anyLink(u) ? mt('up.linked') : mt('up.unlinked')) },
  { key: 'note', label: mt('up.note'), hide: 'sm', format: (v) => v || '—' },
])
async function removeUplinks(ids) {
  for (const id of ids) await api.del(`/uplinks/${id}`)
  toast(mt('up.deleted'))
  load()
}

// 当前选中的上联网口（默认第一个）
const cur = ref('')
watch(() => data.uplinks.map((u) => u.port).join(','), (ports) => {
  const list = ports ? ports.split(',') : []
  if (!list.includes(cur.value)) cur.value = list[0] || ''
}, { immediate: true })
const selUplink = computed(() => data.uplinks.find((u) => u.port === cur.value))
const selPort = computed(() => data.ports.find((p) => p.name === cur.value))
function pickPort(p) {
  if (hasUplink(p)) cur.value = p.name
  else if (!p.used || canShare(p)) openUplink(null, p.name)
  else if (p.router) toast(mt('up.share_need_router'), 'warn')
  else toast(mt('up.port_busy_hint', { port: p.name, by: ifaceLabel(p.used) }), 'warn')
}

// 子接口列表：配置 + 实时状态
const st = (u, s) => u.status.find((x) => x.device === devOf(u, s)) || {}
function stateOf(s, x) {
  if (!x.exists) return [mt('up.st_missing'), 'off']
  if (!x.link) return [mt('up.st_nolink'), 'fault']
  if (x.code) return [errText({ code: x.code, params: {} }), 'fault', x.error] // 中文说明；系统命令的原文放鼠标提示
  if (x.error) return [x.error, 'fault']
  if (s.proto === 'dhcp' && !x.ip) return [mt('up.dhcp_wait'), 'warn']
  return [mt('up.st_ok'), 'ok']
}
const authText = (s) => (s.proto !== 'dhcp' ? '—' : [s.vendor && 'option 60：' + s.vendor, s.client_id && 'option 61', s.opt125 && 'option 125'].filter(Boolean).join(' · ') || '—')
const subRows = computed(() => {
  const u = selUplink.value
  if (!u) return []
  return u.subs.map((s, i) => {
    const x = st(u, s)
    const [state, level] = stateOf(s, x)
    const name = s.vid ? `VLAN ${s.vid}` : mt('up.untagged')
    return { ...s, _i: i, _k: devOf(u, s), _name: isExtra(u, s) ? `${name} · ${devOf(u, s)}` : name, _addr: x.ip ? `${x.ip}/${maskBits(x.mask)}` : '', _state: state, _level: level, _st: x }
  })
})
const maskBits = (m) => (m || '').split('.').reduce((n, o) => n + ((+o).toString(2).match(/1/g) || []).length, 0)
const columns = computed(() => [
  { key: 'vid', label: 'VLAN', sortable: 'num' },
  { key: 'dev', label: mt('up.dev'), hide: 'sm', csv: (r) => r._k },
  { key: 'mac', label: 'MAC', hide: 'all', csv: (r) => r._st.mac || '' },
  { key: 'proto', label: mt('up.proto'), format: (v) => (v === 'dhcp' ? 'DHCP' : mt('up.proto_static_short')) },
  { key: 'addr', label: mt('up.address'), csv: (r) => r._addr + (r._st.gateway ? ' → ' + r._st.gateway : '') },
  { key: 'auth', label: mt('up.auth'), hide: 'md', format: (_, r) => authText(r) },
  { key: 'igmp', label: 'IGMP', hide: 'sm', format: (v) => mt('up.igmp_' + v) },
  { key: 'state', label: mt('ch.state'), csv: (r) => r._state },
])

// 保存整个上联（接口改动都是改上联的子接口列表）
const blankSub = (vid = 0) => ({ id: 0, mac: '', vid, proto: 'dhcp', ip: '', mask: '255.255.255.0', gateway: '', vendor: '', client_id: '', opt125: '', igmp: 'auto', routesText: '' })
const toForm = (s) => ({ ...blankSub(), ...s, routesText: (s.routes || []).map((r) => `${r.target} ${r.mask}`).join('\n') })
function parseRoutes(text) {
  return text.split('\n').map((l) => l.trim()).filter(Boolean).map((l) => {
    const [target, mask] = l.split(/[\s,，]+/)
    return { target: target || '', mask: mask || '' }
  })
}
const toBody = (s) => { const { routesText, _i, _k, _name, _addr, _state, _level, _st, dev: _d, ...rest } = s; return { ...rest, vid: rest.vid || 0, mac: (rest.mac || '').trim(), routes: parseRoutes(routesText || '') } }
// 前端先查 MAC（格式、单播、不能全 0；同一网口不能重复），后端会再查一遍
function macProblem(subs) {
  const seen = new Set()
  for (const x of subs) {
    if (!x.mac) continue
    const m = normMAC(x.mac)
    if (!isMAC(m) || macBad(m)) return mt('errors.bad_mac')
    if (seen.has(m)) return mt('errors.dup_mac', { mac: m })
    seen.add(m)
  }
  return ''
}
async function putUplink(u, subs) {
  await api.put(`/uplinks/${u.id}`, { port: u.port, note: u.note, subs })
}

// 添加 / 修改上联
const up = reactive({ open: false, id: '', port: '', note: '', sub: blankSub(), busy: false, error: '' })
const upForm = ref(null)
// 添加时选的网口是路由系统在用的（共用），或修改的是共用的上联
const upShared = computed(() => (up.id ? !!data.uplinks.find((x) => x.id === up.id)?.shared : !!data.ports.find((p) => p.name === up.port)?.router))
function openUplink(u, port) {
  Object.assign(up, { open: true, id: u?.id || '', port: u?.port || port || addPorts.value[0]?.name || '', note: u?.note || '', sub: blankSub(0), busy: false, error: '' })
}
// 添加时换到共用的网口：VLAN 不能是 0，清空让用户填
watch(() => [up.open, up.port], () => { if (up.open && !up.id && upShared.value && !up.sub.vid) up.sub.vid = '' })
// 共用的网口只能建带 VLAN 的接口（后端会再查一遍）
const vlanProblem = (shared, subs) => (shared && subs.some((x) => !x.vid) ? errText({ code: 'iptv.shared_untagged', params: {} }) : '')
async function saveUplink() {
  if (!upForm.value.validate()) return
  if (!up.id && (up.error = vlanProblem(upShared.value, [up.sub]) || macProblem([up.sub]))) return
  up.busy = true
  up.error = ''
  try {
    if (up.id) {
      const u = data.uplinks.find((x) => x.id === up.id)
      await api.put(`/uplinks/${up.id}`, { port: u.port, note: up.note, subs: u.subs.map((s) => toBody(toForm(s))) })
    } else {
      await api.post('/uplinks', { port: up.port, note: up.note, subs: [toBody(up.sub)] })
      cur.value = up.port
    }
    up.open = false
    toast(mt('up.saved'))
    load()
  } catch (e) { up.error = errText(e) } finally { up.busy = false }
}
async function removeUplink() {
  try {
    await api.del(`/uplinks/${selUplink.value.id}`)
    toast(mt('up.deleted'))
    load()
  } catch (e) { toastError(e) }
}

// 添加 / 修改子接口
const sub = reactive({ open: false, idx: -1, row: null, f: blankSub(), kv: [], busy: false, error: '' })
const subForm = ref(null)
function nextVid() {
  const used = selUplink.value.subs.map((s) => s.vid)
  let v = Math.max(0, ...used) + 1
  while (used.includes(v)) v++
  return v
}
function openSub(r) {
  const x = r?._st || {}
  Object.assign(sub, { open: true, idx: r ? r._i : -1, row: r || null, f: r ? toForm(r) : blankSub(nextVid()), busy: false, error: '',
    kv: r ? [['VLAN', r.vid || mt('up.untagged')], [mt('up.dev'), r._k], [mt('up.mac_now'), x.mac || '—'], [mt('up.proto'), r.proto === 'dhcp' ? 'DHCP' : mt('up.proto_static_short')], [mt('up.address'), r._addr || '—'],
      [mt('up.gateway'), x.gateway || '—'], [mt('up.auth'), authText(r)], ['IGMP', mt('up.igmp_' + r.igmp)], [mt('ch.state'), r._state]] : [] })
}
const subChanged = computed(() => sub.idx >= 0 && sub.row && JSON.stringify(toBody(toForm(sub.row))) !== JSON.stringify(toBody(sub.f)))
async function saveSub() {
  if (!subForm.value.validate()) return
  const u = selUplink.value
  const subs = u.subs.map((s) => toBody(toForm(s)))
  if (sub.idx >= 0) subs[sub.idx] = toBody(sub.f)
  else subs.push(toBody(sub.f))
  if ((sub.error = vlanProblem(u.shared, subs) || macProblem(subs))) return
  sub.busy = true
  sub.error = ''
  try {
    await putUplink(u, subs)
    sub.open = false
    toast(mt('up.saved'))
    load()
  } catch (e) { sub.error = errText(e) } finally { sub.busy = false }
}
// 删除子接口（至少留一个；上联本身用“删除上联”删）
async function removeSubs(keys) {
  const u = selUplink.value
  const subs = u.subs.filter((s) => !keys.includes(devOf(u, s))).map((s) => toBody(toForm(s)))
  if (!subs.length) throw new Error(mt('up.last_sub'))
  await putUplink(u, subs)
  sub.open = false
  toast(mt('up.saved'))
  load()
}
</script>

<style scoped>
.up-ports { padding: var(--sp-4); }
.up-hint { margin-top: var(--sp-3); }
.up-subs { display: flex; flex-direction: column; gap: 6px; }
.up-sub { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; min-width: 0; }
.up-st { max-width: 14em; white-space: normal; align-items: flex-start; }
.up-st :deep(.dot) { flex: none; margin-top: 4px; }
</style>
