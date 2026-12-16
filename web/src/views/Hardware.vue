<template>
  <!-- 硬件信息（只读）：主板与处理器（型号、处理器、内存和交换分区、温度）；网口（芯片、驱动、MAC、链路、用途、总线、设备 ID）；
       存储一行摘要（含 SMART，详情见“存储”页）；全部硬盘（第二块硬盘、U 盘也列出）和挂载点（用量）；
       设备详情（主板 / BIOS、CPU 特性、系统版本、PCI / USB 设备（含 USB 速率））默认折叠 -->
  <PageHeader :title="$t('menu.hardware')" :hint="$t('hw.page_hint')" />
  <Card :title="$t('hw.board_cpu')" icon="cpu">
    <KV grid :items="[
      [$t('hw.product'), model], [$t('hw.cpu'), cpuText], [$t('hw.memory'), memText], [$t('hw.temp'), '', 'temp'],
    ]">
      <template #temp><span :class="{ 'warn-t': temp >= 85 }">{{ temp ? $t('hw.temp_cpu', { v: Math.round(temp) }) : '—' }}</span></template>
    </KV>
  </Card>

  <!-- 网口：用途取网口当前承载的接口（LAN1、WAN1、模块占用……），装了路由系统时用线路名 -->
  <ZqList :title="$t('hw.ports')" icon="port" collapsible collapse-key="sys.hw.nics" :rows="nics" row-key="name" :columns="nicCols" :loaded="loaded"
    :selectable="false" :searchable="false" :empty-text="$t('hw.no_nics')" empty-icon="rj45">
    <template #cell-chip="{ row }"><span :title="row.chip_id">{{ row.chip || '—' }}</span></template>
    <template #cell-link="{ row }">
      <StatusDot v-if="row.link" level="ok">{{ linkText(row) }}</StatusDot>
      <StatusDot v-else level="off">{{ $t('hw.down') }}</StatusDot>
    </template>
  </ZqList>

  <!-- 存储：一行摘要，详情（分区、数据分区用量、各类记录、硬盘健康）在“存储”页 -->
  <div class="card hw-st">
    <span class="hw-si"><Icon name="hdd" :size="18" /></span>
    <div class="hw-st-t">
      <b>{{ $t('hw.storage') }}</b>
      <span class="faint">{{ storageText }}<template v-if="smart"> · <span :class="smartCls">{{ smartText }}</span></template></span>
    </div>
    <router-link to="/system/storage" class="btn">{{ $t('hw.view_storage') }}<Icon name="chevron-right" :size="14" /></router-link>
  </div>

  <!-- 全部硬盘：启动盘以外的第二块硬盘、U 盘等也在这里 -->
  <ZqList :title="$t('hw.disks')" icon="hdd" collapsible collapse-key="sys.hw.disks" :rows="h.disks" row-key="name" :columns="diskCols" :loaded="loaded"
    :selectable="false" :searchable="false" :empty-text="$t('hw.no_disks')" empty-icon="hdd">
    <template #cell-type="{ row }"><Chip :tone="row.removable ? 'warn' : ''">{{ diskType(row) }}</Chip></template>
  </ZqList>

  <!-- 挂载点：各分区、U 盘的挂载位置和用量 -->
  <ZqList :title="$t('hw.mounts')" icon="database" collapsible collapse-key="sys.hw.mounts" :rows="h.mounts" row-key="path" :columns="mountCols" :loaded="loaded"
    :selectable="false" :searchable="false" :empty-text="$t('hw.no_mounts')" empty-icon="database">
    <template #cell-usage="{ row }"><Meter class="hw-meter" :value="row.used" :max="row.total" :fault="90">{{ bytes(row.used) }} / {{ bytes(row.total) }}</Meter></template>
  </ZqList>

  <Card :title="$t('hw.details')" icon="server" collapsible collapse-key="sys.hw.more" :collapsed="true">
    <KV grid :items="[
      [$t('hw.vendor'), h.board.vendor], [$t('hw.board_name'), [h.board.board_vendor, h.board.board_name].filter(Boolean).join(' ')],
      ['BIOS', [h.board.bios_vendor, h.board.bios_version, h.board.bios_date].filter(Boolean).join(' · ')],
      [$t('hw.cores'), h.cpu.cores ? $t('hw.cores_text', { n: h.cpu.cores, s: h.cpu.sockets }) : ''],
      [$t('hw.flags'), h.cpu.flags.length ? h.cpu.flags.join(' ').toUpperCase() : ''], [$t('hw.system'), h.release ? `${h.release} · ${$t('sys.kernel')} ${h.kernel}` : ''],
    ]" />
    <div class="cols hw-tbls">
      <div>
        <h4 class="hw-h4">{{ $t('hw.pci') }}</h4>
        <div class="tbl-wrap capped">
          <table class="tbl">
            <thead><tr><th>{{ $t('hw.slot') }}</th><th>{{ $t('hw.class') }}</th><th class="hide-md hide-sm">{{ $t('hw.id') }}</th><th>{{ $t('hw.driver') }}</th></tr></thead>
            <tbody>
              <tr v-for="x in h.pci" :key="x.slot"><td class="mono">{{ x.slot }}</td><td class="wrap">{{ x.class || '—' }}<div v-if="x.name" class="faint hw-sub">{{ x.name }}</div></td>
                <td class="mono hide-md hide-sm">{{ x.vendor }}:{{ x.device }}</td><td>{{ x.driver || '—' }}</td></tr>
              <tr v-if="loaded && !h.pci.length"><td colspan="4"><Empty small icon="plug-connected" /></td></tr>
            </tbody>
          </table>
        </div>
      </div>
      <div>
        <h4 class="hw-h4">{{ $t('hw.usb') }}</h4>
        <div class="tbl-wrap capped">
          <table class="tbl">
            <thead><tr><th>{{ $t('hw.bus') }}</th><th>{{ $t('hw.device') }}</th><th>{{ $t('hw.usb_speed') }}</th><th class="hide-sm">{{ $t('hw.id') }}</th></tr></thead>
            <tbody>
              <tr v-for="x in h.usb" :key="x.bus"><td class="mono">{{ x.bus }}</td><td class="wrap">{{ [x.manufacturer, x.name].filter(Boolean).join(' ') || '—' }}</td>
                <td class="num">{{ usbSpeed(x.speed) }}</td><td class="mono hide-sm">{{ x.vendor }}:{{ x.product }}</td></tr>
              <tr v-if="loaded && !h.usb.length"><td colspan="4"><Empty small icon="plug-connected" :title="$t('hw.no_usb')" /></td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </Card>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { get } from '../api'
import { bytes } from '../format'
import { t, tm } from '../i18n'
import { toastError } from '../toast'
import { live } from '../live'
import { session } from '../session'
import { ifaceText } from '../alertfmt'
import { useSubscribe } from '../poll'
import Card from '../components/Card.vue'
import Chip from '../components/Chip.vue'
import Meter from '../components/Meter.vue'
import Empty from '../components/Empty.vue'
import ZqList from '../components/ZqList.vue'
import Icon from '../components/Icon.vue'
import KV from '../components/KV.vue'
import PageHeader from '../components/PageHeader.vue'
import StatusDot from '../components/StatusDot.vue'

const h = reactive({ cpu: { flags: [] }, memory: {}, board: {}, disks: [], mounts: [], nics: [], pci: [], usb: [], kernel: '', release: '', smart: [] })
const loaded = ref(false)
const st = ref(null)
onMounted(async () => {
  get('/system/storage').then((v) => { st.value = v }).catch(() => {})
  try { Object.assign(h, await get('/system/hardware')); loaded.value = true } catch (e) { toastError(e) }
})

// 主板与处理器
const model = computed(() => [h.board.vendor, h.board.product].filter(Boolean).join(' '))
const cpuText = computed(() => [h.cpu.model, h.cpu.cores && t('hw.cores_short', { n: h.cpu.cores }) + (h.cpu.mhz ? ' ' + (h.cpu.mhz / 1000).toFixed(1) + ' GHz' : '')].filter(Boolean).join(' · '))
const memText = computed(() => (h.memory.total ? `${bytes(h.memory.total)}（${t('hw.available', { v: bytes(h.memory.available) })}）`
  + (h.memory.swap_total ? ' · ' + t('hw.swap', { v: bytes(h.memory.swap_total) }) : '') : ''))
const temp = computed(() => live.status.cpu_temp || 0)

// 网口用途：路由系统的网口视图里承载的接口名（线路名、LAN1、VLAN 20），没装路由系统时用基座网口状态里的接口
const hasRouter = computed(() => (session.modules || []).some((m) => m.name === 'router'))
const pvSub = useSubscribe(() => (hasRouter.value ? '/m/router/monitor/ports' : ''), 30000)
function useOf(name) {
  const pv = (pvSub.data.value || []).find((p) => p.name === name)
  if (pv) {
    if (pv.kind === 'claimed') {
      const m = (session.modules || []).find((x) => x.name === pv.claimed_by)
      return t('hw.used_by', { m: m ? tm(m, m.title) : pv.claimed_by || '' })
    }
    const names = (pv.items || []).map((it) => it.label || ifaceText(it.name)).filter(Boolean)
    if (names.length) return names.join('、')
    if (pv.kind === 'idle' || !pv.kind) return ''
  }
  const p = live.ports.find((x) => x.name === name)
  return p?.iface ? ifaceText(p.iface) : ''
}
const nics = computed(() => h.nics.map((x) => ({ ...x, use: useOf(x.name) })))
const nicCols = computed(() => [
  { key: 'name', label: t('hw.port'), class: 'mono' },
  { key: 'chip', label: t('hw.chip'), hide: 'sm', csv: (x) => x.chip || '' },
  { key: 'driver', label: t('hw.driver'), hide: 'md' },
  { key: 'mac', label: 'MAC', class: 'mono', hide: 'md' },
  { key: 'link', label: t('hw.link2'), csv: (x) => (x.link ? linkText(x) : t('hw.down')) },
  { key: 'use', label: t('hw.use') },
  { key: 'bus', label: t('hw.bus'), class: 'mono', hide: 'md' },
  { key: 'pci_id', label: t('hw.pci_id'), class: 'mono', hide: 'md', format: (v, x) => nicID(x), csv: (x) => nicID(x) },
])
// 链路：“1000M 全双工 / 半双工”（读不到双工时只写速率）
const linkText = (x) => (x.speed ? [t('hw.speed', { v: x.speed }), x.duplex && t('hw.duplex_' + x.duplex)].filter(Boolean).join(' ') : t('hw.up'))
// 网口的设备 ID（厂商:设备，PCI 网卡读 PCI 的，USB 网卡取芯片 ID 里的）
const nicID = (x) => (x.vendor ? `${x.vendor}:${x.device}` : String(x.chip_id || '').replace(/^\S+\s+/, '')) || ''

// 全部硬盘、挂载点
const diskType = (d) => (d.removable ? t('hw.removable') : d.rotational ? t('hw.hdd') : t('hw.ssd'))
const diskCols = computed(() => [
  { key: 'name', label: t('hw.disk'), class: 'mono' },
  { key: 'model', label: t('hw.model'), class: 'wrap' },
  { key: 'size', label: t('hw.size'), class: 'r num', format: (v) => bytes(v) },
  { key: 'type', label: t('hw.type'), csv: (d) => diskType(d) },
])
const mountCols = computed(() => [
  { key: 'path', label: t('hw.mount'), class: 'mono' },
  { key: 'dev', label: t('hw.dev'), class: 'mono', hide: 'sm' },
  { key: 'fs', label: t('hw.fs'), hide: 'sm' },
  { key: 'usage', label: t('hw.usage'), csv: (m) => `${bytes(m.used)} / ${bytes(m.total)}` },
])
// USB 速率：Mb/s，1000 以上写成 Gb/s
function usbSpeed(v) {
  const n = +v
  if (!n) return '—'
  return n >= 1000 ? `${+(n / 1000).toFixed(1)} Gb/s` : `${n} Mb/s`
}

// 硬盘健康（第一块硬盘的 SMART）
const smart = computed(() => (h.smart || [])[0] || null)
const smartText = computed(() => (smart.value ? t('hw.smart_' + (smart.value.status || 'unknown')) : ''))
const smartCls = computed(() => ({ warn: 'warn-t', fail: 'danger-t' }[smart.value?.status] || ''))

// 存储摘要：启动硬盘型号、容量、类型 · 数据分区用量
const storageText = computed(() => {
  const s = st.value
  if (!s) return '-'
  const parts = []
  if (s.disk) parts.push([s.disk.model || s.disk.name, bytes(s.disk.size), s.disk.ssd ? t('hw.ssd') : t('hw.hdd')].filter(Boolean).join(' · '))
  if (s.data?.total) parts.push(t(s.data.mounted ? 'hw.data_used' : 'hw.data_used_sys', { used: bytes(s.data.used), total: bytes(s.data.total), p: s.data.percent }))
  return parts.join(' · ') || '-'
})
</script>

<style scoped>
.hw-st { margin-top: var(--sp-4);
  display: flex; align-items: center; gap: 12px; padding: 14px 20px; }
.hw-si { flex: none; width: 36px; height: 36px; display: grid; place-items: center; border-radius: var(--r-md); background: var(--surface-3); color: var(--text-2); }
.hw-st-t { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.hw-st-t .faint { font-size: var(--fs-12); line-height: 1.5; overflow-wrap: anywhere; }
.hw-st .btn { flex: none; }
.hw-tbls { margin-top: var(--sp-4); }
.hw-sub { font-size: var(--fs-12); }
.hw-meter { min-width: 120px; }
@media (max-width: 760px) { .hw-meter { min-width: 96px; } }
.hw-h4 { margin: 0 0 8px; font-size: var(--fs-12); font-weight: 500; color: var(--text-3); }
@media (max-width: 760px) {
  .hw-st { flex-wrap: wrap; padding: 14px 16px; }
  .hw-st-t { flex-basis: calc(100% - 48px); }
  .hw-st .btn { margin-left: 48px; }
}
</style>
