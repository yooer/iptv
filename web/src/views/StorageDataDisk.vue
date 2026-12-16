<template>
  <!-- 数据盘（系统设置 → 存储）：系统盘以外的独立硬盘，单盘 / RAID0 / RAID1 / RAID5；新建、导入、换盘、删除，使用者额度。
       决定：docs/decisions/2026-12-09-基座数据盘-独立硬盘和RAID.md -->
  <div class="card">
    <div class="card-h">
      <div><h3><Icon name="server" :size="16" />{{ $t('datadisk.title') }}</h3><p>{{ subText }}</p></div>
      <div class="hd-r">
        <StatusDot v-if="d.state !== 'none'" :level="STATE_DOT[d.state] || 'off'" :pulse="d.state === 'rebuilding' || d.state === 'syncing'">{{ $t('datadisk.st_' + d.state) }}</StatusDot>
        <button type="button" class="btn ghost sm" :class="{ busy: scanning }" :disabled="running" @click="rescan"><Icon name="refresh" :size="14" />{{ $t('datadisk.rescan') }}</button>
      </div>
    </div>
    <div class="card-b">
      <!-- 正在执行的操作 -->
      <Note v-if="running" kind="info" class="dd-gap">
        <b>{{ $t('datadisk.op_' + d.job.op) }}</b> · {{ $t('datadisk.step', { n: d.job.step, m: d.job.steps }) }}
        <Meter :value="d.job.step" :max="d.job.steps || 1" :warn="101" :fault="101" />
        <span v-if="d.job.op === 'remove'" class="hint">{{ $t('datadisk.removing_hint') }}</span>
      </Note>
      <Note v-else-if="d.job && d.job.done && !d.job.ok && !jobSeen" kind="bad" class="dd-gap">{{ $t('datadisk.op_fail', { op: $t('datadisk.op_' + d.job.op) }) }}{{ jobErr }}</Note>

      <!-- 没有数据盘 -->
      <template v-if="d.state === 'none'">
        <Empty small icon="server" :title="$t('datadisk.none')" :sub="$t('datadisk.none_hint')">
          <button type="button" class="btn pri" :disabled="running || !usable.length" @click="openCreate"><Icon name="plus" :size="14" />{{ $t('datadisk.create') }}</button>
        </Empty>
        <div v-if="d.found.length" class="dd-gap">
          <h4 class="dd-h4">{{ $t('datadisk.found') }}</h4>
          <div v-for="f in d.found" :key="f.uuid" class="dd-found">
            <div><b>{{ levelName(f.level) }}</b> · <span class="num">{{ bytes(f.size) }}</span> · <span class="mono">{{ f.disks.join(', ') }}</span>
              <span class="hint">{{ $t(f.own ? 'datadisk.found_own' : 'datadisk.found_other') }}</span></div>
            <ConfirmButton btn-class="btn sm" :danger="false" :disabled="running" :title="$t('datadisk.import')" :message="$t('datadisk.import_msg')" :ok-text="$t('datadisk.import')" :action="() => doImport(f.uuid)">
              <Icon name="download" :size="14" />{{ $t('datadisk.import') }}
            </ConfirmButton>
          </div>
        </div>
      </template>

      <!-- 有数据盘 -->
      <template v-else>
        <Note v-if="STATE_NOTE[d.state]" :kind="STATE_NOTE[d.state]" class="dd-gap">{{ $t('datadisk.note_' + d.state, { n: d.missing }) }}<template v-if="d.state === 'error' && d.error">：{{ d.error }}</template></Note>
        <template v-if="d.mount">
          <div class="st-big"><b class="num">{{ bytes(d.used) }}</b><span class="faint">/ {{ bytes(d.total) }} · {{ $t('storage.used') }} <span class="num" :class="{ 'warn-t': d.percent >= 90 }">{{ d.percent }}%</span></span></div>
          <Meter :value="d.used" :max="d.total" :warn="90" :fault="97" class="dd-meter" />
        </template>
        <KV grid :items="[
          [$t('datadisk.level'), levelName(d.level)],
          [$t('datadisk.mount'), d.mount || '—'],
          [$t('datadisk.tolerance'), $t('datadisk.tol_' + (TOL[d.level] || 0))],
          [$t('datadisk.created'), d.created ? fmtTime(d.created) : '—'],
          ...(d.sync >= 0 ? [[$t('datadisk.sync'), d.sync + '%']] : []),
        ]" />

        <h4 class="dd-h4">{{ $t('datadisk.members') }}</h4>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr><th>{{ $t('datadisk.c_disk') }}</th><th class="hide-sm">{{ $t('datadisk.c_model') }}</th><th>{{ $t('datadisk.c_size') }}</th><th>{{ $t('datadisk.c_state') }}</th></tr></thead>
            <tbody>
              <tr v-for="m in d.members" :key="m.part">
                <td class="mono">{{ m.disk }} <span class="faint">({{ m.part }})</span></td>
                <td class="hide-sm">{{ diskOf(m.disk).model || '—' }}</td>
                <td class="num">{{ diskOf(m.disk).size ? bytes(diskOf(m.disk).size) : '—' }}</td>
                <td><StatusDot :level="MEMBER_DOT[m.state] || 'warn'">{{ memberState(m.state) }}</StatusDot></td>
              </tr>
              <tr v-for="i in d.missing" :key="'x' + i"><td colspan="4"><StatusDot level="fault">{{ $t('datadisk.member_missing') }}</StatusDot></td></tr>
            </tbody>
          </table>
        </div>

        <div class="dd-ops">
          <button v-if="d.state === 'degraded'" type="button" class="btn pri" :disabled="running" @click="openReplace"><Icon name="swap" :size="14" />{{ $t('datadisk.replace') }}</button>
          <button type="button" class="btn danger" :disabled="running" @click="openRemove"><Icon name="trash" :size="14" />{{ $t('datadisk.remove') }}</button>
        </div>

        <!-- 使用者和额度 -->
        <h4 class="dd-h4">{{ $t('datadisk.claims') }} <span v-if="d.mount" class="faint">{{ $t('datadisk.alloc', { a: bytes(d.alloc), t: bytes(d.total) }) }}</span></h4>
        <div class="tbl-wrap">
          <table class="tbl">
            <thead><tr><th>{{ $t('datadisk.c_user') }}</th><th class="hide-sm">{{ $t('datadisk.c_dir') }}</th><th>{{ $t('datadisk.c_quota') }}</th><th class="r">{{ $t('list.ops') }}</th></tr></thead>
            <tbody>
              <tr v-for="c in d.claims" :key="c.user">
                <td class="wrap"><b>{{ c.title }}</b><span class="sub2 mono">{{ c.user }}</span></td>
                <td class="hide-sm mono">{{ c.dir }}</td>
                <td class="wrap">
                  <Meter :value="c.used" :max="c.quota"><span class="num">{{ bytes(c.used) }} / {{ bytes(c.quota) }}</span></Meter>
                  <Badge v-if="c.over" kind="warn">{{ $t('datadisk.over') }}</Badge>
                </td>
                <td class="r">
                  <button type="button" class="btn link" :disabled="!d.mount" @click="openQuota(c)"><Icon name="edit" :size="14" /><span class="t">{{ $t('datadisk.quota') }}</span></button>
                  <ConfirmButton :disabled="!d.mount" :title="$t('datadisk.claim_del')" :message="$t('datadisk.claim_del_msg', { t: c.title, dir: c.dir })" :ok-text="$t('common.delete')" :action="() => delClaim(c)">
                    <Icon name="trash" :size="14" /><span class="t">{{ $t('common.delete') }}</span>
                  </ConfirmButton>
                </td>
              </tr>
              <tr v-if="!d.claims.length"><td colspan="4"><Empty small icon="database" :title="$t('datadisk.no_claims')" /></td></tr>
            </tbody>
          </table>
        </div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('datadisk.claims_hint') }}</span></div>
      </template>
    </div>
  </div>

  <!-- 新建数据盘 -->
  <Modal :open="cr.open" :title="$t('datadisk.create')" @close="cr.open = false">
    <div class="form">
      <div class="fld">
        <span class="fld-l">{{ $t('datadisk.level') }}</span>
        <Seg v-model="cr.level" :options="LEVELS.map((l) => ({ value: l, label: levelName(l) }))" />
        <span class="hint">{{ $t('datadisk.lv_' + cr.level) }}</span>
      </div>
      <div class="fld">
        <span class="fld-l">{{ $t('datadisk.pick', { n: $t('datadisk.need_' + cr.level) }) }}</span>
        <label v-for="x in d.disks" :key="x.dev" class="check-row dd-pick" :class="{ off: !x.usable }">
          <input v-model="cr.disks" type="checkbox" class="chk" :value="x.dev" :disabled="!x.usable" />
          <span><b class="mono">{{ x.dev }}</b> · {{ x.model || '—' }} · <span class="num">{{ bytes(x.size) }}</span> · {{ kindName(x) }}
            <span v-if="!x.usable" class="hint">（{{ $t('datadisk.r_' + x.reason) }}）</span>
            <span v-else-if="x.has_data" class="warn-t">（{{ x.fs ? $t('datadisk.has_fs', { fs: x.fs }) : $t('datadisk.has_data') }}）</span></span>
        </label>
      </div>
      <Note v-if="cr.disks.length" :kind="countOK ? 'info' : 'warn'">
        <template v-if="countOK">{{ $t('datadisk.summary', { cap: bytes(capacity), tol: $t('datadisk.tol_' + (TOL[cr.level] || 0)) }) }}</template>
        <template v-else>{{ $t('datadisk.need_' + cr.level) }}</template>
      </Note>
      <Note v-if="d.old_paid?.length" kind="warn">{{ $t('datadisk.old_paid', { list: d.old_paid.join('、') }) }}</Note>
      <Note kind="bad">{{ $t('datadisk.format_warn', { list: cr.disks.join(', ') || '—' }) }}</Note>
      <div class="fld">
        <label for="dd-cf" class="req">{{ $t('datadisk.type_confirm', { w: $t('datadisk.word_format') }) }}</label>
        <input id="dd-cf" v-model="cr.word" class="inp" autocomplete="off" />
      </div>
      <Note v-if="cr.error" kind="bad">{{ cr.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="cr.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn dg" :class="{ busy: cr.busy }" :disabled="!countOK || cr.word.trim() !== $t('datadisk.word_format')" @click="doCreate">{{ $t('datadisk.create_ok') }}</button>
    </template>
  </Modal>

  <!-- 删除数据盘 -->
  <Modal :open="rm.open" :title="$t('datadisk.remove')" size="sm" @close="rm.open = false">
    <div class="form">
      <Note kind="bad">{{ $t('datadisk.remove_warn') }}</Note>
      <div class="fld">
        <label for="dd-rm" class="req">{{ $t('datadisk.type_confirm', { w: $t('datadisk.word_delete') }) }}</label>
        <input id="dd-rm" v-model="rm.word" class="inp" autocomplete="off" />
      </div>
      <Note v-if="rm.error" kind="bad">{{ rm.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="rm.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn dg" :class="{ busy: rm.busy }" :disabled="rm.word.trim() !== $t('datadisk.word_delete')" @click="doRemove">{{ $t('datadisk.remove') }}</button>
    </template>
  </Modal>

  <!-- 换盘 -->
  <Modal :open="rp.open" :title="$t('datadisk.replace')" @close="rp.open = false">
    <div class="form">
      <p>{{ $t('datadisk.replace_hint') }}</p>
      <div class="fld">
        <span class="fld-l">{{ $t('datadisk.pick_new') }}</span>
        <label v-for="x in d.disks" :key="x.dev" class="check-row dd-pick" :class="{ off: !x.usable }">
          <input v-model="rp.disk" type="radio" class="rad" :value="x.dev" :disabled="!x.usable" />
          <span><b class="mono">{{ x.dev }}</b> · {{ x.model || '—' }} · <span class="num">{{ bytes(x.size) }}</span>
            <span v-if="!x.usable" class="hint">（{{ $t('datadisk.r_' + x.reason) }}）</span>
            <span v-else-if="x.has_data" class="warn-t">（{{ $t('datadisk.has_data') }}）</span></span>
        </label>
        <span v-if="!usable.length" class="hint">{{ $t('datadisk.no_new') }}</span>
      </div>
      <Note kind="warn">{{ $t('datadisk.replace_warn') }}</Note>
      <Note v-if="rp.error" kind="bad">{{ rp.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="rp.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: rp.busy }" :disabled="!rp.disk" @click="doReplace">{{ $t('datadisk.replace_ok') }}</button>
    </template>
  </Modal>

  <!-- 改额度 -->
  <Modal :open="qt.open" :title="qt.c ? $t('datadisk.quota_title', { t: qt.c.title }) : ''" size="sm" @close="qt.open = false">
    <div class="form">
      <div class="fld">
        <label for="dd-q" class="req">{{ $t('datadisk.quota_gb') }}</label>
        <input id="dd-q" v-model.number="qt.gb" type="number" min="1" step="1" class="inp" />
        <span class="hint">{{ $t('datadisk.quota_max', { v: bytes(quotaMax) }) }}</span>
      </div>
      <Note v-if="qt.error" kind="bad">{{ qt.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="qt.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: qt.busy }" :disabled="!(qt.gb >= 1)" @click="doQuota">{{ $t('common.save') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { api, get, post, put } from '../api'
import { bytes, datetime } from '../format'
import { errText, t } from '../i18n'
import { toast, toastError } from '../toast'
import Badge from '../components/Badge.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import KV from '../components/KV.vue'
import Meter from '../components/Meter.vue'
import Modal from '../components/Modal.vue'
import Note from '../components/Note.vue'
import Seg from '../components/Seg.vue'
import StatusDot from '../components/StatusDot.vue'

const GB = 1024 ** 3
const LEVELS = ['single', 'raid0', 'raid1', 'raid5']
const TOL = { raid1: 1, raid5: 1 } // 最多能坏几块盘
const STATE_DOT = { ok: 'ok', syncing: 'info', degraded: 'warn', rebuilding: 'warn', failed: 'fault', missing: 'fault', error: 'fault' }
const STATE_NOTE = { syncing: 'info', degraded: 'warn', rebuilding: 'info', failed: 'bad', missing: 'bad', error: 'bad' }
const MEMBER_DOT = { in_sync: 'ok', spare: 'info', faulty: 'fault' }

const d = reactive({ state: 'none', level: '', mount: '', total: 0, used: 0, percent: 0, created: 0, members: [], missing: 0, sync: -1, error: '', disks: [], found: [], claims: [], alloc: 0, job: null, old_paid: [] })
const scanning = ref(false)
const jobSeen = ref(false)
const running = computed(() => !!(d.job && !d.job.done))
const usable = computed(() => d.disks.filter((x) => x.usable))
const levelName = (l) => (l ? t('datadisk.lv_name_' + l) : '—')
const kindName = (x) => t('storage.kind_' + x.kind)
const diskOf = (dev) => d.disks.find((x) => x.dev === dev) || {}
const fmtTime = (s) => datetime(s)
const jobErr = computed(() => (d.job && d.job.error ? '：' + d.job.error : ''))
function memberState(s) {
  const k = 'datadisk.m_' + s
  const v = t(k)
  return v === k ? s : v
}
const subText = computed(() => {
  if (d.state === 'none') return t('datadisk.sub_none')
  return [levelName(d.level), d.total ? bytes(d.total) : '', d.mount ? d.mount : ''].filter(Boolean).join(' · ')
})

// 有操作在执行时每 2 秒刷新
let timer = 0
async function load() {
  try {
    const was = running.value
    Object.assign(d, await get('/system/datadisk'))
    if (was && d.job && d.job.done) {
      if (d.job.ok) toast(t('datadisk.op_done', { op: t('datadisk.op_' + d.job.op) }))
      jobSeen.value = false
    }
  } catch (e) { toastError(e) }
  clearTimeout(timer)
  if (running.value || d.state === 'rebuilding' || d.state === 'syncing') timer = setTimeout(load, running.value ? 2000 : 10000)
}
onMounted(() => { jobSeen.value = true; load() })
onBeforeUnmount(() => clearTimeout(timer))

async function rescan() {
  scanning.value = true
  try { Object.assign(d, await post('/system/datadisk/rescan')); toast(t('datadisk.rescanned')) } catch (e) { toastError(e) } finally { scanning.value = false }
}

// ---------- 新建 ----------
const cr = reactive({ open: false, level: 'single', disks: [], word: '', busy: false, error: '' })
function openCreate() { Object.assign(cr, { open: true, level: usable.value.length >= 2 ? 'raid1' : 'single', disks: [], word: '', busy: false, error: '' }) }
const countOK = computed(() => {
  const n = cr.disks.length
  return { single: n === 1, raid0: n >= 2 && n <= 8, raid1: n === 2, raid5: n >= 3 && n <= 8 }[cr.level]
})
// 可用容量：按最小的那块盘算
const capacity = computed(() => {
  const sizes = cr.disks.map((x) => diskOf(x).size || 0)
  if (!sizes.length) return 0
  const min = Math.min(...sizes)
  return { single: min, raid0: min * sizes.length, raid1: min, raid5: min * (sizes.length - 1) }[cr.level] || 0
})
async function doCreate() {
  cr.busy = true
  cr.error = ''
  try {
    Object.assign(d, await post('/system/datadisk', { disks: cr.disks, level: cr.level, confirm: 'format' }))
    cr.open = false
    load()
  } catch (e) { cr.error = errText(e) } finally { cr.busy = false }
}

// ---------- 导入 ----------
async function doImport(uuid) {
  try { Object.assign(d, await post('/system/datadisk/import', { uuid })); load() } catch (e) { toastError(e) }
}

// ---------- 删除 ----------
const rm = reactive({ open: false, word: '', busy: false, error: '' })
function openRemove() { Object.assign(rm, { open: true, word: '', busy: false, error: '' }) }
async function doRemove() {
  rm.busy = true
  rm.error = ''
  try {
    Object.assign(d, await api('DELETE', '/system/datadisk', { confirm: 'delete' }))
    rm.open = false
    load()
  } catch (e) { rm.error = errText(e) } finally { rm.busy = false }
}

// ---------- 换盘 ----------
const rp = reactive({ open: false, disk: '', busy: false, error: '' })
function openReplace() { Object.assign(rp, { open: true, disk: '', busy: false, error: '' }) }
async function doReplace() {
  rp.busy = true
  rp.error = ''
  try {
    Object.assign(d, await post('/system/datadisk/replace', { disk: rp.disk }))
    rp.open = false
    load()
  } catch (e) { rp.error = errText(e) } finally { rp.busy = false }
}

// ---------- 额度 ----------
const qt = reactive({ open: false, c: null, gb: 1, busy: false, error: '' })
const quotaMax = computed(() => (qt.c ? Math.max(0, d.total - d.alloc + qt.c.quota) : 0))
function openQuota(c) { Object.assign(qt, { open: true, c, gb: Math.round(c.quota / GB), busy: false, error: '' }) }
async function doQuota() {
  qt.busy = true
  qt.error = ''
  try {
    Object.assign(d, await put('/system/datadisk/claims/' + encodeURIComponent(qt.c.user), { quota: Math.round(qt.gb * GB) }))
    qt.open = false
    toast(t('common.saved'))
  } catch (e) { qt.error = errText(e) } finally { qt.busy = false }
}
async function delClaim(c) {
  try { Object.assign(d, await api('DELETE', '/system/datadisk/claims/' + encodeURIComponent(c.user))); toast(t('datadisk.claim_deleted')) } catch (e) { toastError(e) }
}
</script>

<style scoped>
.dd-gap { margin-bottom: 12px; }
.dd-gap .meter { display: flex; margin: 6px 0 2px; }
.dd-h4 { margin: 18px 0 8px; font-size: var(--fs-14); font-weight: 600; }
.dd-h4 .faint { font-weight: 400; font-size: var(--fs-12); margin-left: 6px; }
.dd-meter { display: flex; margin: 10px 0 14px; }
.dd-found { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); }
.dd-found .hint { display: block; }
.dd-ops { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.dd-pick { align-items: flex-start; padding: 6px 0; }
.dd-pick.off { cursor: not-allowed; opacity: 0.6; }
</style>
