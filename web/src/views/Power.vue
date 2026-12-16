<template>
  <!-- 重启关机：立即操作（页面右上角）和计划任务 -->
  <PageHeader :title="$t('menu.power')" :hint="$t('power.page_hint')">
    <template #actions>
      <ConfirmButton btn-class="btn" :title="$t('power.reboot')" :ok-text="$t('power.reboot')" :message="$t('power.reboot_confirm')" :action="() => now('reboot')">
        <Icon name="refresh" :size="14" />{{ $t('power.reboot_now') }}
      </ConfirmButton>
      <ConfirmButton btn-class="btn danger" :title="$t('power.poweroff')" :ok-text="$t('power.poweroff')" :message="$t('power.poweroff_confirm')" :action="() => now('poweroff')">
        <Icon name="plug-connected-x" :size="14" />{{ $t('power.poweroff') }}
      </ConfirmButton>
    </template>
  </PageHeader>

  <ZqList ref="list" :rows="rows" :loaded="loaded" store-key="power" :title="$t('power.schedules2')" :sub="$t('power.hint')" icon="clock" collapsible collapse-key="sys.power.plans" :columns="columns"
    toggle-key="enabled" :placeholder="$t('power.search')" :add-label="$t('power.add')" :empty-text="$t('power.empty')" empty-icon="clock"
    exportable :export-columns="ioCols" :importer="importer"
    :name-key="whenText" :delete-message="(n) => (n > 1 ? $t('power.delete_many', { n }) : $t('power.delete_confirm'))"
    :enable-action="(ids) => setEnabled(ids, true)" :disable-action="(ids) => setEnabled(ids, false)" :delete-action="remove"
    @add="open()" @edit="open">
    <template #cell-action="{ row }"><Chip :tone="row.action === 'poweroff' ? 'bad' : ''">{{ $t('power.' + row.action) }}</Chip><span v-if="row.action === 'restart'" class="pw-mods">{{ modsText(row) }}</span></template>
    <template #cell-enabled="{ row }">
      <ConfirmSwitch :model-value="row.enabled" :label="$t('power.enabled')" :off-message="$t('power.disable_confirm')" :action="(v) => toggle(row, v)" />
    </template>
  </ZqList>

  <Drawer :open="ed.open" icon="clock" :title="ed.id ? $t('power.edit') : $t('power.add')" :sub="$t('power.drawer_sub')" @close="ed.open = false">
    <div class="form">
      <div class="fld">
        <label class="req">{{ $t('power.action') }}</label>
        <Seg v-model="ed.f.action" :options="[{ value: 'reboot', label: $t('power.reboot') }, { value: 'restart', label: $t('power.restart') }, { value: 'poweroff', label: $t('power.poweroff') }]" />
      </div>
      <div v-if="ed.f.action === 'restart'" class="fld" :class="{ 'has-err': ed.tried && !ed.f.modules.length }">
        <label class="req">{{ $t('power.modules') }}</label>
        <div class="picks">
          <button v-for="m in modChoices" :key="m.name" type="button" :class="{ on: ed.f.modules.includes(m.name) }" :aria-pressed="ed.f.modules.includes(m.name)" @click="toggleMod(m.name)">{{ m.label }}</button>
        </div>
        <div class="err-t">{{ $t('power.pick_module') }}</div>
        <div class="hint">{{ $t('power.restart_hint') }}</div>
      </div>
      <div class="fld">
        <label class="req">{{ $t('power.repeat') }}</label>
        <Seg v-model="ed.f.repeat" :options="['once', 'daily', 'weekly'].map((r) => ({ value: r, label: $t('power.repeat_' + r) }))" />
      </div>
      <div v-if="ed.f.repeat === 'once'" class="fld" :class="{ 'has-err': ed.tried && !ed.f.date }">
        <label class="req" for="pw-date">{{ $t('power.date') }}</label>
        <input id="pw-date" v-model="ed.f.date" type="date" class="inp" />
        <div class="err-t">{{ $t('validate.required') }}</div>
      </div>
      <div v-if="ed.f.repeat === 'weekly'" class="fld" :class="{ 'has-err': ed.tried && !ed.f.days.length }">
        <label class="req">{{ $t('power.days') }}</label>
        <div class="picks">
          <button v-for="d in 7" :key="d" type="button" :class="{ on: ed.f.days.includes(d) }" :aria-pressed="ed.f.days.includes(d)" @click="toggleDay(d)">{{ $t('power.day_l' + d) }}</button>
        </div>
        <div class="err-t">{{ $t('power.pick_day') }}</div>
      </div>
      <div class="fld" :class="{ 'has-err': ed.tried && !ed.f.time }">
        <label class="req" for="pw-time">{{ $t('power.time') }}</label>
        <input id="pw-time" v-model="ed.f.time" type="time" class="inp pw-time" />
        <div class="err-t">{{ $t('validate.required') }}</div>
      </div>
      <div class="fld">
        <label for="pw-note">{{ $t('power.note') }}</label>
        <input id="pw-note" v-model.trim="ed.f.note" class="inp" maxlength="32" />
      </div>
      <div class="fld swrow"><label>{{ $t('power.enabled') }}</label><Switch v-model="ed.f.enabled" :label="$t('power.enabled')" /></div>
      <Note v-if="ed.f.action === 'poweroff'" kind="warn">{{ $t('power.poweroff_warn') }}</Note>
      <Note v-if="ed.error" kind="bad">{{ ed.error }}</Note>
    </div>
    <template #footer>
      <button v-if="ed.id" type="button" class="btn danger start" @click="list.askDelete([ed.row])"><Icon name="trash" :size="14" />{{ $t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" @click="save">{{ $t('common.save') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../api'
import { errText, t, tm } from '../i18n'
import { datetime, relTime } from '../format'
import { toast, toastError } from '../toast'
import Icon from '../components/Icon.vue'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Drawer from '../components/Drawer.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import Seg from '../components/Seg.vue'
import Switch from '../components/Switch.vue'
import ZqList from '../components/ZqList.vue'
import { session } from '../session'

const list = ref(null)
const rows = ref([])
const loaded = ref(false)
async function load() {
  try { rows.value = (await get('/system/power')).schedules } catch (e) { toastError(e) }
  loaded.value = true
}
onMounted(load)

function whenText(p) {
  if (p.repeat === 'once') return `${p.date} ${p.time}`
  if (p.repeat === 'daily') return t('power.every_day', { time: p.time })
  return t('power.every_week', { days: (p.days || []).map((d) => t('power.day' + d)).join('、'), time: p.time })
}
// 重复：“每周 · 星期一、四 04:30”“一次 · 2026-11-15 03:00”“每天 · 04:30”
function repeatText(p) {
  const head = t('power.repeat_' + p.repeat)
  if (p.repeat === 'once') return `${head} · ${p.date} ${p.time}`
  if (p.repeat === 'daily') return `${head} · ${p.time}`
  return `${head} · ${(p.days || []).map((d) => t('power.day_l' + d)).join('、')} ${p.time}`
}
// 重启模块：可选的是已安装、没停用的模块（含系统模块），显示模块名称
const modLabel = (name) => { const m = (session.modules || []).find((x) => x.name === name); return m ? tm(m, m.title) : name }
const modChoices = computed(() => {
  const list = (session.modules || []).map((m) => ({ name: m.name, label: tm(m, m.title) }))
  // 编辑时已勾选、但现在已卸载或停用的模块也列出来，方便取消
  for (const n of ed.f.modules || []) if (!list.some((x) => x.name === n)) list.push({ name: n, label: n })
  return list
})
const modsText = (p) => (p.modules || []).map(modLabel).join('、')
const actionText = (p) => (p.action === 'restart' ? `${t('power.restart')}：${modsText(p)}` : t('power.' + p.action))
const columns = computed(() => [
  { key: 'action', label: t('power.action'), csv: actionText },
  { key: 'when', label: t('power.repeat'), format: (v, p) => repeatText(p), csv: (p) => repeatText(p) },
  { key: 'next', label: t('power.next'), class: 'num', hide: 'sm', format: (v) => (v ? relTime(v) : ''), csv: (p) => (p.next ? datetime(p.next) : '') },
  { key: 'enabled', label: t('power.status'), csv: (p) => (p.enabled ? t('list.enabled') : t('list.disabled')) },
  { key: 'note', label: t('power.note'), class: 'faint hide-sm', hide: 'md' },
])

// ---------- 导入 / 导出：动作、重复、日期或星期、时间、备注、启用 ----------
const ACT = { reboot: ['reboot', '重启', 'Reboot'], poweroff: ['poweroff', '关机', 'Power off'], restart: ['restart', '重启模块', 'Restart modules'] }
const REP = { once: ['once', '一次', 'Once'], daily: ['daily', '每天', 'Daily'], weekly: ['weekly', '每周', 'Weekly'] }
const pickKey = (m, v) => Object.keys(m).find((k) => m[k].some((x) => x.toLowerCase() === String(v).trim().toLowerCase()) || t((m === ACT ? 'power.' : 'power.repeat_') + k) === v) || ''
// 星期：1–7 或“一、四”“周一 周四”
const WD = '一二三四五六日'
const parseDays = (v) => String(v).split(/[\s,，、;；]+/).filter(Boolean).map((x) => { const y = x.replace(/^(星期|周)/, ''); return /^[1-7]$/.test(y) ? +y : WD.indexOf(y) + 1 })
// 模块：模块名或模块名称，用顿号、逗号或空格分隔
const parseMods = (v) => String(v || '').split(/[\s,，、;；]+/).filter(Boolean).map((x) => {
  const m = (session.modules || []).find((y) => y.name === x || tm(y, y.title) === x || y.title === x)
  return m ? m.name : x
})
const ioCols = computed(() => [
  { key: 'action', label: t('power.action'), csv: (p) => t('power.' + p.action) },
  { key: 'repeat', label: t('power.repeat'), csv: (p) => t('power.repeat_' + p.repeat) },
  { key: 'date', label: t('power.date_days'), csv: (p) => (p.repeat === 'once' ? p.date : p.repeat === 'weekly' ? (p.days || []).join(' ') : '') },
  { key: 'time', label: t('power.time'), csv: (p) => p.time },
  { key: 'note', label: t('power.note'), csv: (p) => p.note || '' },
  { key: 'enabled', label: t('power.enabled'), csv: (p) => (p.enabled ? t('power.yes') : t('power.no')) },
  { key: 'modules', label: t('power.modules'), csv: (p) => (p.modules || []).join(' ') },
])
const importer = computed(() => ({
  columns: [
    { key: 'action', label: t('power.action'), required: true, check: (v) => (pickKey(ACT, v) ? '' : t('power.bad_action')) },
    { key: 'repeat', label: t('power.repeat'), required: true, check: (v) => (pickKey(REP, v) ? '' : t('power.bad_repeat')) },
    { key: 'date', label: t('power.date_days'), default: '' },
    { key: 'time', label: t('power.time'), required: true, check: (v) => (/^([01]\d|2[0-3]):[0-5]\d$/.test(v) ? '' : t('power.bad_time')) },
    { key: 'note', label: t('power.note'), default: '' },
    { key: 'enabled', label: t('power.enabled'), default: '' },
    { key: 'modules', label: t('power.modules'), default: '' },
  ],
  unique: (r) => [r.action, r.repeat, r.date, r.time].join('|'),
  uniqueScope: 'batch',
  example: '重启,每周,1 4,04:30,每周例行,是',
  hint: t('power.import_hint'),
  replace: { label: t('power.import_replace'), warn: t('power.import_replace_warn') },
  save: async (list, { replace } = {}) => {
    const schedules = list.map((r) => {
      const repeat = pickKey(REP, r.repeat)
      const action = pickKey(ACT, r.action)
      return { action, modules: action === 'restart' ? parseMods(r.modules) : [], repeat, date: repeat === 'once' ? r.date : '', days: repeat === 'weekly' ? parseDays(r.date) : [], time: r.time, note: r.note,
        enabled: !/^(否|no|false|0|停用)$/i.test(r.enabled || '') }
    })
    const r = await post('/system/power/schedules/import', { schedules, replace: !!replace })
    toast(t('power.imported', { n: r.added }))
    await load()
  },
}))

async function now(action) {
  try { await post('/system/power/' + action); toast(t('power.' + action + '_started')) } catch (e) { toastError(e) }
}

// ---------- 新建 / 编辑计划 ----------
const ed = reactive({ open: false, id: '', row: null, busy: false, error: '', tried: false, f: {} })
function open(p) {
  Object.assign(ed, { open: true, id: p?.id || '', row: p || null, error: '', tried: false,
    f: { action: p?.action || 'reboot', modules: [...(p?.modules || [])], repeat: p?.repeat || 'daily', date: p?.date || '', days: [...(p?.days || [])], time: p?.time || '04:00', note: p?.note || '', enabled: p ? p.enabled : true } })
}
function toggleMod(n) {
  const i = ed.f.modules.indexOf(n)
  if (i >= 0) ed.f.modules.splice(i, 1)
  else ed.f.modules.push(n)
}
function toggleDay(d) {
  const i = ed.f.days.indexOf(d)
  if (i >= 0) ed.f.days.splice(i, 1)
  else { ed.f.days.push(d); ed.f.days.sort() }
}
async function save() {
  const f = ed.f
  ed.tried = true
  if (!f.time || (f.repeat === 'once' && !f.date) || (f.repeat === 'weekly' && !f.days.length) || (f.action === 'restart' && !f.modules.length)) return
  ed.error = ''
  ed.busy = true
  try {
    if (ed.id) await put(`/system/power/schedules/${ed.id}`, f)
    else await post('/system/power/schedules', f)
    ed.open = false
    toast(t('common.saved'))
    load()
  } catch (e) { ed.error = errText(e) } finally { ed.busy = false }
}

// ---------- 启用 / 停用、删除 ----------
async function toggle(p, enabled) {
  try { await put(`/system/power/schedules/${p.id}`, { ...p, enabled }); load() } catch (e) { toastError(e); throw e }
}
async function setEnabled(ids, enabled) {
  try {
    for (const p of rows.value.filter((x) => ids.includes(x.id))) await put(`/system/power/schedules/${p.id}`, { ...p, enabled })
  } finally { load() }
}
async function remove(ids) {
  await post('/system/power/schedules/delete', { ids })
  if (ids.includes(ed.id)) ed.open = false
  load()
}
</script>

<style scoped>
.pw-time { max-width: 160px; }
.pw-mods { margin-left: 6px; }
</style>
