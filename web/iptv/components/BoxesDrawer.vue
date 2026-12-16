<template>
  <!-- 电视盒子（IPTV 0.6.3）：装了我们电视播放器的盒子每分钟报到一次，这里看在线 / 离线、正在看的频道、播放器版本。
       只给管理员和工程（房间终端的地址不给前台看）。备注用弹出层改；删除（盒子撤走了）二次确认。离线不主动提醒（用户定） -->
  <Drawer :open="open" icon="device-tv" size="wide" :title="mt('box.title')" :sub="mt('box.sub')" @close="emit('close')">
    <Note v-if="error" kind="bad">{{ error }}</Note>
    <ZqList :rows="list.boxes" :loaded="loaded" store-key="iptv-boxes" icon="device-tv" :columns="columns" :filters="filters"
      v-model:filter-value="only" :placeholder="mt('box.search')" :empty-text="mt('box.empty')" empty-icon="device-tv"
      :row-class="(b) => (b.state === 'offline' ? 'zq-row-off' : b.state === 'stalled' ? 'zq-row-warn' : '')"
      :filter="(b, k) => [b.note, b.ip, b.mac, b.host, b.name, b.model].some((x) => String(x || '').toLowerCase().includes(k))">
      <template #bulk="{ rows: picked }">
        <ConfirmButton btn-class="btn sm danger" :message="mt('box.delete_confirm', { n: picked.length })" :action="() => remove(picked)">
          <Icon name="trash" :size="14" />{{ t('common.delete') }}
        </ConfirmButton>
      </template>
      <template #cell-note="{ row }"><b v-if="row.note">{{ row.note }}</b><span v-else class="faint">{{ mt('box.no_note') }}</span></template>
      <template #cell-state="{ row }">
        <StatusDot :level="LEVEL[row.state]" :title="row.state === 'stalled' ? mt('box.stalled_tip') : ''">{{ mt('box.state_' + row.state) }}</StatusDot>
        <div v-if="row.state === 'offline'" class="faint bx-sub">{{ mt('box.last', { ago: relTime(row.last) }) }}</div>
      </template>
      <template #cell-ip="{ row }">
        <span class="mono">{{ row.ip }}</span>
        <div v-if="row.host || row.mac" class="faint bx-sub" :title="row.mac || ''">{{ row.host || row.mac }}</div>
      </template>
      <template #cell-version="{ row }">
        <span :class="{ 'warn-t': old(row) }" :title="old(row) ? mt('box.old_tip', { v: list.latest }) : ''">{{ row.version || '—' }}</span>
      </template>
      <template #ops="{ row }">
        <button type="button" class="btn link" :title="mt('box.edit_note')" @click.stop="edit(row)">
          <Icon name="edit" :size="15" /><span class="t">{{ mt('box.edit_note') }}</span>
        </button>
      </template>
      <template #after><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('box.hint') }}</span></div></template>
    </ZqList>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ t('common.close') }}</button>
    </template>
  </Drawer>

  <Modal :open="ed.open" :title="mt('box.edit_note')" size="sm" @close="ed.open = false">
    <div class="form">
      <KV :items="[[mt('box.ip'), ed.box?.ip || '—'], [mt('box.model'), ed.box?.model || '—']]" label-width="96px" />
      <div class="fld" :class="{ 'has-err': ed.err }">
        <label for="iptv-box-note">{{ mt('box.note') }}</label>
        <input id="iptv-box-note" v-model="ed.note" class="inp" maxlength="32" :placeholder="mt('box.note_ph')" @keyup.enter="save" />
        <div class="err-t">{{ ed.err }}</div>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" :disabled="ed.busy" @click="save">{{ t('common.save') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { ConfirmButton, Drawer, Icon, KV, Modal, Note, StatusDot, ZqList, datetime, errText, moduleApi, moduleT, relTime, t, toast, usePoll } from '@zq/sdk'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close', 'changed'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const list = ref({ boxes: [], online: 0, offline: 0, latest: '', code: 0 })
const loaded = ref(false)
const error = ref('')
const only = ref('all')
const LEVEL = { watching: 'ok', online: 'ok', stalled: 'warn', offline: 'off' }

async function load() {
  if (!props.open) return
  try {
    list.value = await api.get('/boxes')
    error.value = ''
    loaded.value = true
  } catch (e) { error.value = errText(e) }
}
watch(() => props.open, (o) => { if (o) { only.value = 'all'; load() } })
usePoll(load, 10000, { immediate: false })

const old = (b) => list.value.code > 0 && b.code > 0 && b.code < list.value.code
const filters = computed(() => [
  { value: 'all', label: mt('box.all', { n: list.value.boxes.length }) },
  { value: 'online', label: mt('box.only_online', { n: list.value.online }), test: (b) => b.state !== 'offline' },
  { value: 'offline', label: mt('box.only_offline', { n: list.value.offline }), test: (b) => b.state === 'offline' },
  { value: 'old', label: mt('box.only_old'), test: old },
])
const columns = computed(() => [
  { key: 'note', label: mt('box.note'), sortable: true, csv: (b) => b.note },
  { key: 'state', label: mt('box.state'), csv: (b) => mt('box.state_' + b.state) },
  { key: 'ip', label: mt('box.ip'), csv: (b) => b.ip },
  { key: 'mac', label: 'MAC', hide: 'all' },
  { key: 'name', label: mt('box.channel'), format: (v, b) => (b.state === 'offline' || !v ? '—' : v) },
  { key: 'version', label: mt('box.version'), sortable: true, csv: (b) => b.version },
  { key: 'model', label: mt('box.model'), hide: 'md', format: (v, b) => [v, b.android ? 'Android ' + b.android : ''].filter(Boolean).join(' · ') || '—' },
  { key: 'how', label: mt('box.how'), hide: 'md', format: (v) => (v ? mt('box.how_' + v) : '—') },
  { key: 'last', label: mt('box.last_seen'), hide: 'sm', sortable: 'num', format: (v) => datetime(v) },
])

const ed = reactive({ open: false, box: null, note: '', err: '', busy: false })
function edit(b) { Object.assign(ed, { open: true, box: b, note: b.note || '', err: '', busy: false }) }
async function save() {
  ed.busy = true
  try {
    await api.put(`/boxes/${ed.box.id}`, { note: ed.note })
    ed.open = false
    toast(mt('box.saved'))
    load()
    emit('changed')
  } catch (e) { ed.err = errText(e) } finally { ed.busy = false }
}
async function remove(picked) {
  await api.post('/boxes/delete', { ids: picked.map((b) => b.id) })
  toast(mt('box.deleted', { n: picked.length }))
  load()
  emit('changed')
}
</script>

<style scoped>
.bx-sub { font-size: var(--fs-12); }
</style>
