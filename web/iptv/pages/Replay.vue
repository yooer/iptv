<template>
  <!-- 回放（IPTV 1.3.1 单独一个菜单，用户 2026-12-10 定；原来在服务设置的“回放”页签）：
       概况、存储（录到哪里、数据盘 / 系统盘用量、录像目录、允许系统盘、暂停）、录制设置（保留天数、空间上限）、开了回放的频道（点行看详情，编辑、清空录像） -->
  <PageHeader :title="mt('rp.page_title')" :hint="mt('rp.page_hint')">
    <template #actions>
      <a class="btn" href="#/m/iptv/channels"><Icon name="plus" :size="15" />{{ mt('rp.add_channels') }}</a>
    </template>
  </PageHeader>
  <LicenseBar :lic="lic" />

  <div class="stats rich">
    <StatCard :dot="whereLevel" :value="whereShort" :label="mt('rp.where')" :meta="whereMeta" />
    <StatCard icon="database" :value="bytes(st.bytes || 0)" :label="mt('rp.stat_used')" :meta="st.on ? mt('rp.stat_limit', { limit: bytes(st.limit || 0) }) : '—'" />
    <StatCard icon="channels" :value="chs.length" :label="mt('rp.stat_channels')" :meta="mt('rp.stat_channels_meta', { rec: recChs.length, op: chs.length - recChs.length })" />
    <StatCard :dot="recChs.length && recN < recChs.length ? 'warn' : recN ? 'ok' : 'off'" :value="`${recN} / ${recChs.length}`" :label="mt('rp.stat_recording')"
      :meta="recChs.length - recN ? mt('rp.stat_not_recording', { n: recChs.length - recN }) : mt('rp.stat_all_recording')" />
  </div>

  <!-- 存储：录到哪里由基座的数据盘决定，没有数据盘时可以手动允许用系统盘 -->
  <Card :title="mt('rp.storage')" :sub="mt('rp.storage_sub')" icon="database" flush collapsible collapse-key="iptv.rp.storage">
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ mt('rp.where') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.where_help') }}</span></div></div>
        <div class="ctl"><StatusDot :level="whereLevel">{{ whereText }}</StatusDot></div>
      </div>
      <div v-if="st.disk" class="srow">
        <div class="sl"><b>{{ mt('rp.disk') }}</b><div v-if="st.raid" class="help"><span>{{ mt('rp.disk_raid', { raid: st.raid }) }}</span></div></div>
        <div class="ctl">
          <StatusDot v-if="st.reason === 'disk_down'" level="fault">{{ mt('rp.disk_down_short') }}</StatusDot>
          <Meter v-else :value="st.used" :max="st.total" :fault="90">{{ mt('rp.part_of', { used: bytes(st.used || 0), total: bytes(st.total || 0), free: bytes((st.total || 0) - (st.used || 0)) }) }}</Meter>
        </div>
      </div>
      <div v-else class="srow">
        <div class="sl"><b>{{ mt('rp.disk') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.no_disk_help') }}</span></div></div>
        <div class="ctl"><span class="faint">{{ mt('rp.no_disk_short') }}</span><a class="btn link" href="#/system/storage">{{ mt('rp.go_storage') }}</a></div>
      </div>
      <!-- 基座 1.0.5 起：数据盘上分给 IPTV 的额度（第一次开录制时申请 90%，在存储页改） -->
      <div v-if="st.disk && st.reason !== 'disk_down'" class="srow">
        <div class="sl"><b>{{ mt('rp.quota') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.quota_help') }}</span></div></div>
        <div class="ctl inl">
          <Meter v-if="st.quota" :value="st.bytes" :max="st.quota">{{ bytes(st.bytes || 0) }} / {{ bytes(st.quota) }}</Meter>
          <span v-else class="faint">{{ mt('rp.quota_none') }}</span>
          <a class="btn link" href="#/system/storage">{{ mt('rp.go_quota') }}</a>
        </div>
      </div>
      <div v-if="st.on === 'system'" class="srow">
        <div class="sl"><b>{{ mt('rp.sys_part') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.sys_part_help') }}</span></div></div>
        <div class="ctl">
          <Meter :value="st.used" :max="st.total" :warn="50" :fault="70">{{ mt('rp.part_of', { used: bytes(st.used || 0), total: bytes(st.total || 0), free: bytes((st.total || 0) - (st.used || 0)) }) }}</Meter>
        </div>
      </div>
      <div v-if="st.on" class="srow">
        <div class="sl"><b>{{ mt('rp.rec_used') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.rec_used_help') }}</span></div></div>
        <div class="ctl"><Meter :value="st.bytes" :max="st.limit">{{ bytes(st.bytes || 0) }} / {{ bytes(st.limit || 0) }}</Meter></div>
      </div>
      <div v-if="st.dir" class="srow">
        <div class="sl"><b>{{ mt('rp.dir') }}</b></div>
        <div class="ctl inl"><input class="inp mono" :value="st.dir" readonly :aria-label="mt('rp.dir')" /><CopyButton :text="st.dir" /></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ mt('rp.record_system') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.record_system_hint') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.record_system" :label="mt('rp.record_system')" /></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ mt('rp.record_pause') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.record_pause_hint') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.record_pause" :label="mt('rp.record_pause')" /></div>
      </div>
    </div>
    <Note v-if="st.reason" :kind="st.reason === 'paused' ? 'info' : st.reason === 'disk_down' ? 'bad' : 'warn'">{{ mt('rp.reason_' + st.reason) }}<template v-if="st.claim_err">（{{ st.claim_err }}）</template></Note>
    <Note v-if="st.over && !st.reason" kind="warn">{{ mt('rp.quota_over') }}</Note>
    <Note v-if="['degraded', 'rebuilding', 'syncing'].includes(st.disk_state)" :kind="st.disk_state === 'degraded' ? 'bad' : 'warn'">{{ mt('rp.disk_' + st.disk_state) }}</Note>
  </Card>

  <!-- 录制设置 -->
  <Card :title="mt('rp.rec_settings')" :sub="mt('rp.card_sub')" icon="settings" flush collapsible collapse-key="iptv.rp.settings">
    <div class="srows">
      <div v-for="k in ['record_days', 'record_limit']" :key="k" class="srow">
        <div class="sl">
          <label :for="'rp-' + k"><b>{{ mt('rp.' + k) }}</b></label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('rp.' + k + '_hint', { min: range[k][0], max: range[k][1] }) }}</span></div>
          <div v-if="errOf(k)" class="err-t">{{ errOf(k) }}</div>
        </div>
        <div class="ctl"><label class="unit-inp"><input :id="'rp-' + k" v-model.number="f[k]" type="number" :min="range[k][0]" :max="range[k][1]" class="inp num" /><em>{{ mt('unit.' + range[k][2]) }}</em></label></div>
      </div>
    </div>
  </Card>

  <!-- 开了回放的频道 -->
  <ZqList :rows="chs" :loaded="loaded" store-key="iptv-replay" :title="mt('rp.channels')" icon="clock" collapsible collapse-key="iptv.rp.channels"
    :columns="columns" :selectable="false" :empty-text="mt('rp.none')" empty-icon="clock" exportable :export-name="mt('rp.channels')"
    @row-click="openDetail">
    <template #cell-name="{ row }"><b>{{ row.name }}</b></template>
    <template #cell-state="{ row }">
      <StatusDot v-if="row.mode === 'operator'" level="ok">{{ mt('rp.st_operator') }}</StatusDot>
      <StatusDot v-else :level="row.recording ? 'ok' : 'off'">{{ mt(row.recording ? 'rp.st_recording' : 'rp.st_stopped') }}</StatusDot>
      <div v-if="row.dropped" class="warn-t hint">{{ mt('rp.dropped', { n: row.dropped }) }}</div>
    </template>
    <template #cell-gaps="{ row }">
      <span v-if="row.mode !== 'record'">—</span>
      <span v-else :class="{ 'warn-t': row.gaps }">{{ row.gaps ? mt('rp.gaps_n', { n: row.gaps }) : mt('rp.gaps_none') }}</span>
    </template>
    <template #ops="{ row }">
      <a class="btn link" :href="'#/m/iptv/channels?edit=' + row.id" :title="t('common.edit')" @click.stop><Icon name="edit" :size="14" /><span class="t">{{ t('common.edit') }}</span></a>
      <ConfirmButton v-if="row.mode === 'record'" btn-class="btn link danger" :disabled="!row.bytes" :message="mt('rp.clear_confirm', { name: row.name, size: bytes(row.bytes || 0) })" :action="() => clear(row)">
        <Icon name="trash" :size="14" /><span class="t">{{ mt('rp.clear') }}</span>
      </ConfirmButton>
    </template>
  </ZqList>

  <Drawer :open="!!dc" icon="clock" :title="dc ? dc.name : ''" :sub="dc ? mt('rp.mode_' + dc.mode) : ''" @close="dc = null">
    <DrawerSection v-if="dc" :title="mt('rp.title')"><ReplayPanel :id="dc.id" /></DrawerSection>
    <template #footer><button type="button" class="btn ghost" @click="dc = null">{{ t('common.close') }}</button></template>
  </Drawer>

  <SaveBar :dirty="dirty" :busy="busy" @save="save" @reset="reset">
    <template v-if="riskText" #save>
      <ConfirmButton btn-class="btn pri" :danger="false" :disabled="busy" :message="riskText" :action="save">{{ t('common.save') }}</ConfirmButton>
    </template>
  </SaveBar>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import {
  Card, ConfirmButton, CopyButton, Drawer, DrawerSection, Icon, Meter, Note, PageHeader, SaveBar, StatCard, StatusDot, Switch, ZqList,
  bytes, datetime, moduleApi, moduleT, t, toast, toastError, useDirty, usePoll,
} from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'
import ReplayPanel from '../components/ReplayPanel.vue'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const lic = ref(null)

// 录到哪里、用量、各频道（GET /replay，每 30 秒刷新）
const st = ref({})
const loaded = ref(false)
async function loadStatus() {
  try { st.value = await api.get('/replay'); loaded.value = true } catch (e) { if (!loaded.value) toastError(e) }
}
usePoll(loadStatus, 30000)
const chs = computed(() => st.value.channels || [])
const recChs = computed(() => chs.value.filter((c) => c.mode === 'record'))
const recN = computed(() => recChs.value.filter((c) => c.recording).length)
const whereText = computed(() => {
  if (st.value.on === 'disk') return st.value.raid ? mt('rp.on_disk_raid', { raid: st.value.raid }) : mt('rp.on_disk')
  if (st.value.on === 'system') return mt('rp.on_system')
  return mt('rp.on_none')
})
const whereShort = computed(() => mt(st.value.on === 'disk' ? 'rp.on_disk' : st.value.on === 'system' ? 'rp.short_system' : 'rp.on_none'))
const whereMeta = computed(() => (st.value.reason ? mt('rp.short_' + st.value.reason) : st.value.on ? mt('rp.days_keep', { n: st.value.days || 0 }) : ''))
const whereLevel = computed(() => (st.value.on === 'disk' && !st.value.reason ? 'ok' : st.value.on && !st.value.reason ? 'warn' : 'fault'))

const columns = computed(() => [
  { key: 'name', label: mt('rp.col_name') },
  { key: 'mode', label: mt('rp.col_mode'), format: (v) => mt('rp.mode_' + v) },
  { key: 'days', label: mt('rp.col_days'), format: (v) => mt('rp.days_n', { n: v }) },
  { key: 'state', label: mt('rp.col_state'), csv: (r) => (r.mode === 'operator' ? mt('rp.st_operator') : mt(r.recording ? 'rp.st_recording' : 'rp.st_stopped')) },
  { key: 'bytes', label: mt('rp.col_size'), class: 'num', format: (v, r) => (r.mode === 'record' ? bytes(v || 0) : '—') },
  { key: 'first', label: mt('rp.col_from'), hide: 'sm', format: (v, r) => (r.mode !== 'record' ? '—' : v ? datetime(v) : mt('rp.from_none')) },
  { key: 'gaps', label: mt('rp.gaps'), hide: 'md', csv: (r) => (r.mode === 'record' ? r.gaps || 0 : '') },
])

const dc = ref(null)
function openDetail(c) { dc.value = c }

async function clear(c) {
  try {
    await api.post('/replay/clear', { ids: [c.id] })
    toast(mt('rp.cleared', { name: c.name }))
    loadStatus()
  } catch (e) { toastError(e) }
}

// 录制设置（存在服务设置里：读全部设置、只改回放这几项再整体保存）
const range = { record_days: [1, 30, 'day'], record_limit: [0, 1048576, 'gb'] }
const f = reactive({ record_days: 3, record_limit: 0, record_system: false, record_pause: false })
const saved = ref({})
const { dirty, mark, reset } = useDirty(() => f)
const busy = ref(false)
const errOf = (k) => {
  const v = f[k], [min, max] = range[k]
  return Number.isInteger(v) && v >= min && v <= max ? '' : mt('set.range_err', { min, max })
}
// 允许用系统盘、暂停全部录制：保存前二次确认
const riskText = computed(() => [
  !saved.value.record_system && f.record_system ? mt('rp.record_system_confirm') : '',
  !saved.value.record_pause && f.record_pause ? mt('rp.pause_confirm') : '',
].filter(Boolean).join(' '))
async function loadSettings() {
  try {
    const [s, inf] = await Promise.all([api.get('/settings'), api.get('/info')])
    lic.value = inf.license
    for (const k of Object.keys(f)) f[k] = s[k]
    saved.value = { ...f }
    mark()
  } catch (e) { toastError(e) }
}
onMounted(loadSettings)
async function save() {
  if (errOf('record_days') || errOf('record_limit')) return
  busy.value = true
  try {
    const s = await api.get('/settings') // 其他设置用最新的，只改回放这几项
    await api.put('/settings', { ...s, ...f })
    saved.value = { ...f }
    mark()
    toast(mt('set.saved'))
    loadStatus()
  } catch (e) { toastError(e) } finally { busy.value = false }
}
</script>

