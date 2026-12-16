<template>
  <!-- 房间资料（基座 1.0.6）：房间号、楼栋、楼层、房型、备注；其他模块（电话、智慧桌面等）按这里选房间。前台只能看 -->
  <PageHeader :title="$t('menu.rooms')" :hint="$t('rooms.page_hint')">
    <template v-if="canEdit" #actions>
      <button type="button" class="btn" @click="openBatch"><Icon name="layers" :size="15" />{{ $t('rooms.batch') }}</button>
    </template>
  </PageHeader>
  <div class="stats">
    <StatCard :value="String(rows.length)" :label="$t('rooms.total')" icon="building" />
    <StatCard :value="String(buildings.length)" :label="$t('rooms.buildings')" icon="layers" />
    <StatCard :value="String(floors)" :label="$t('rooms.floors')" icon="bars" />
  </div>
  <ZqList ref="list" :rows="rows" :loaded="loaded" store-key="rooms" :columns="columns" :filters="filters"
    :placeholder="$t('rooms.search')" :add-label="canEdit ? $t('rooms.add') : ''" :empty-text="$t('rooms.empty')" :empty-sub="canEdit ? $t('rooms.empty_sub') : ''" empty-icon="building"
    name-key="number" :selectable="canEdit" :delete-action="canEdit ? removeMany : null" exportable :export-name="$t('menu.rooms')"
    :importer="canEdit ? importer : null" :can-edit="() => canEdit" @add="openCreate" @edit="openEdit">
    <template #cell-number="{ row }"><b>{{ row.number }}</b></template>
    <template #cell-type="{ row }"><Chip v-if="row.type">{{ row.type }}</Chip><span v-else class="faint">—</span></template>
    <template #cell-remark="{ row }"><span v-if="row.remark" class="trunc" :title="row.remark">{{ row.remark }}</span><span v-else class="faint">—</span></template>
  </ZqList>

  <!-- 新增 / 编辑 -->
  <Drawer :open="ed.open" icon="building" :title="ed.id ? ed.number0 : $t('rooms.add')" :sub="$t('rooms.edit_sub')" @close="ed.open = false">
    <div class="form">
      <div class="fld" :class="{ 'has-err': ed.tried && !ed.number }">
        <label class="req" for="rm-num">{{ $t('rooms.number') }}</label>
        <input id="rm-num" v-model.trim="ed.number" class="inp mono" maxlength="16" :placeholder="$t('rooms.number_ph')" autocomplete="off" />
        <div class="err-t">{{ $t('validate.required') }}</div>
      </div>
      <div class="fld">
        <label for="rm-bld">{{ $t('rooms.building') }}</label>
        <input id="rm-bld" v-model.trim="ed.building" class="inp" maxlength="16" :placeholder="$t('rooms.building_ph')" list="rm-blds" />
        <datalist id="rm-blds"><option v-for="b in buildings" :key="b" :value="b" /></datalist>
      </div>
      <div class="fld">
        <label for="rm-floor">{{ $t('rooms.floor') }}</label>
        <input id="rm-floor" v-model.trim="ed.floor" class="inp" maxlength="8" />
      </div>
      <div class="fld">
        <label for="rm-type">{{ $t('rooms.type') }}</label>
        <input id="rm-type" v-model.trim="ed.type" class="inp" maxlength="16" :placeholder="$t('rooms.type_ph')" list="rm-types" />
        <datalist id="rm-types"><option v-for="x in types" :key="x" :value="x" /></datalist>
      </div>
      <div class="fld">
        <label for="rm-remark">{{ $t('rooms.remark') }}</label>
        <input id="rm-remark" v-model.trim="ed.remark" class="inp" maxlength="64" />
      </div>
      <Note v-if="ed.error" kind="bad">{{ ed.error }}</Note>
    </div>
    <template #footer>
      <button v-if="ed.id" type="button" class="btn danger start" @click="list.askDelete([ed.row])"><Icon name="trash" :size="14" />{{ $t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" @click="save">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 批量生成：楼层范围 + 房号范围，先预览再生成 -->
  <Drawer :open="bt.open" icon="layers" :title="$t('rooms.batch')" :sub="$t('rooms.batch_sub')" @close="bt.open = false">
    <DrawerSection :title="$t('rooms.batch_rule')">
      <div class="form">
        <div class="row2">
          <div class="fld">
            <label class="req" for="rm-ff">{{ $t('rooms.floor_from') }}</label>
            <input id="rm-ff" v-model.number="bt.f.floor_from" type="number" min="1" max="99" class="inp num" @input="bt.plan = null" />
          </div>
          <div class="fld">
            <label class="req" for="rm-ft">{{ $t('rooms.floor_to') }}</label>
            <input id="rm-ft" v-model.number="bt.f.floor_to" type="number" min="1" max="99" class="inp num" @input="bt.plan = null" />
          </div>
        </div>
        <div class="row2">
          <div class="fld">
            <label class="req" for="rm-rf">{{ $t('rooms.room_from') }}</label>
            <input id="rm-rf" v-model.number="bt.f.room_from" type="number" min="1" max="99" class="inp num" @input="bt.plan = null" />
          </div>
          <div class="fld">
            <label class="req" for="rm-rt">{{ $t('rooms.room_to') }}</label>
            <input id="rm-rt" v-model.number="bt.f.room_to" type="number" min="1" max="99" class="inp num" @input="bt.plan = null" />
          </div>
        </div>
        <div class="fld">
          <label>{{ $t('rooms.room_digits') }}</label>
          <Seg v-model="bt.f.room_digits" :options="[{ value: 2, label: $t('rooms.digits2') }, { value: 1, label: $t('rooms.digits1') }]" @change="bt.plan = null" />
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('rooms.digits_hint', { a: example }) }}</span></div>
        </div>
        <div class="fld">
          <label for="rm-skip">{{ $t('rooms.skip') }}</label>
          <input id="rm-skip" v-model.trim="bt.f.skip" class="inp mono" maxlength="10" :placeholder="$t('rooms.skip_ph')" @input="bt.plan = null" />
        </div>
        <div class="fld">
          <label for="rm-bbld">{{ $t('rooms.building') }}</label>
          <input id="rm-bbld" v-model.trim="bt.f.building" class="inp" maxlength="16" list="rm-blds" @input="bt.plan = null" />
        </div>
        <div class="fld">
          <label for="rm-btype">{{ $t('rooms.type') }}</label>
          <input id="rm-btype" v-model.trim="bt.f.type" class="inp" maxlength="16" list="rm-types" @input="bt.plan = null" />
        </div>
        <div class="fld">
          <label>{{ $t('rooms.existing') }}</label>
          <Seg v-model="bt.f.existing" :options="[{ value: 'skip', label: $t('rooms.exist_skip') }, { value: 'overwrite', label: $t('rooms.exist_overwrite') }]" @change="bt.plan = null" />
        </div>
      </div>
    </DrawerSection>
    <DrawerSection v-if="bt.plan" :title="$t('rooms.preview')">
      <p><b>{{ $t('rooms.plan_sum', { new: bt.plan.new, overwrite: bt.plan.overwrite, exists: bt.plan.exists, skipped: bt.plan.skipped_digits }) }}</b></p>
      <div class="tbl-wrap">
        <table class="tbl">
          <thead><tr><th>{{ $t('rooms.number') }}</th><th>{{ $t('rooms.floor') }}</th><th>{{ $t('rooms.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="it in bt.plan.items.slice(0, 200)" :key="it.number">
              <td class="mono">{{ it.number }}</td><td>{{ it.floor }}</td>
              <td><Chip :tone="it.status === 'new' ? 'ok' : it.status === 'overwrite' ? 'warn' : 'muted'">{{ $t('rooms.st_' + it.status) }}</Chip></td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="bt.plan.items.length > 200" class="faint">{{ $t('rooms.plan_more', { n: bt.plan.items.length - 200 }) }}</p>
    </DrawerSection>
    <Note v-if="bt.error" kind="bad">{{ bt.error }}</Note>
    <template #footer>
      <button type="button" class="btn ghost" @click="bt.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn" :class="{ busy: bt.busy && !bt.plan }" :disabled="bt.busy" @click="preview">{{ $t('rooms.do_preview') }}</button>
      <button type="button" class="btn pri" :class="{ busy: bt.busy && bt.plan }" :disabled="bt.busy || !bt.plan || !(bt.plan.new + bt.plan.overwrite)" @click="runBatch">
        {{ $t('rooms.do_batch', { n: bt.plan ? bt.plan.new + bt.plan.overwrite : 0 }) }}
      </button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import Icon from '../components/Icon.vue'
import Chip from '../components/Chip.vue'
import Drawer from '../components/Drawer.vue'
import DrawerSection from '../components/DrawerSection.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import Seg from '../components/Seg.vue'
import StatCard from '../components/StatCard.vue'
import ZqList from '../components/ZqList.vue'
import { get, post, put } from '../api'
import { session } from '../session'
import { errText, t } from '../i18n'
import { datetime } from '../format'
import { toast, toastError } from '../toast'

const list = ref(null)
const rows = ref([])
const loaded = ref(false)
const canEdit = computed(() => ['admin', 'engineer'].includes(session.user?.role))

const uniq = (a) => [...new Set(a.filter(Boolean))].sort((x, y) => x.localeCompare(y, 'zh-CN', { numeric: true }))
const buildings = computed(() => uniq(rows.value.map((r) => r.building)))
const types = computed(() => uniq(rows.value.map((r) => r.type)))
const floors = computed(() => uniq(rows.value.map((r) => (r.building || '') + '\u0000' + r.floor).filter((x) => !x.endsWith('\u0000'))).length)

const num = (v) => (/^\d+$/.test(v) ? Number(v) : Infinity)
const columns = computed(() => [
  { key: 'number', label: t('rooms.number'), sortable: 'num', sortBy: (r) => num(r.number), csv: (r) => r.number },
  { key: 'building', label: t('rooms.building'), sortable: true },
  { key: 'floor', label: t('rooms.floor'), sortable: 'num', sortBy: (r) => num(r.floor), hide: 'sm' },
  { key: 'type', label: t('rooms.type'), sortable: true, csv: (r) => r.type },
  { key: 'remark', label: t('rooms.remark'), hide: 'sm', class: 'faint', csv: (r) => r.remark },
  { key: 'created', label: t('rooms.created'), hide: 'all', csv: (r) => datetime(r.created) },
])
// 按楼栋筛选（只有一个楼栋或都没填时只有“全部”）
const filters = computed(() => [
  { value: 'all', label: t('list.all') },
  ...(buildings.value.length > 1 ? buildings.value.map((b) => ({ value: 'b:' + b, label: b, test: (r) => r.building === b })) : []),
])

async function load() {
  try { rows.value = (await get('/rooms')).items } catch (e) { toastError(e) }
  loaded.value = true
}
onMounted(load)

// ---------- 导入：导出的 CSV 改了可以直接导入，房间号已有的按导入内容更新 ----------
const importer = computed(() => ({
  columns: [
    { key: 'number', label: t('rooms.number'), required: true, check: (v) => ([...v].length <= 16 ? '' : t('rooms.too_long', { n: 16 })) },
    { key: 'building', label: t('rooms.building'), default: '', check: (v) => ([...v].length <= 16 ? '' : t('rooms.too_long', { n: 16 })) },
    { key: 'floor', label: t('rooms.floor'), default: '', check: (v) => ([...v].length <= 8 ? '' : t('rooms.too_long', { n: 8 })) },
    { key: 'type', label: t('rooms.type'), default: '', check: (v) => ([...v].length <= 16 ? '' : t('rooms.too_long', { n: 16 })) },
    { key: 'remark', label: t('rooms.remark'), default: '', check: (v) => ([...v].length <= 64 ? '' : t('rooms.too_long', { n: 64 })) },
  ],
  unique: (r) => r.number.toLowerCase(),
  uniqueScope: 'batch',
  example: '8101,A 座,8,大床房,',
  hint: t('rooms.import_hint'),
  save: async (items) => {
    const p = await post('/rooms/import', { items, existing: 'overwrite' })
    await load()
    toast(t('rooms.import_done', { new: p.new, overwrite: p.overwrite }))
  },
}))

// ---------- 新增 / 编辑 ----------
const ed = reactive({ open: false, id: 0, row: null, number0: '', number: '', building: '', floor: '', type: '', remark: '', error: '', busy: false, tried: false })
function openCreate() {
  Object.assign(ed, { open: true, id: 0, row: null, number0: '', number: '', building: buildings.value.length === 1 ? buildings.value[0] : '', floor: '', type: '', remark: '', error: '', tried: false })
}
function openEdit(r) {
  Object.assign(ed, { open: true, id: r.id, row: r, number0: r.number, number: r.number, building: r.building, floor: r.floor, type: r.type, remark: r.remark, error: '', tried: false })
}
async function save() {
  ed.tried = true
  if (!ed.number) return
  ed.error = ''
  ed.busy = true
  try {
    const body = { number: ed.number, building: ed.building, floor: ed.floor, type: ed.type, remark: ed.remark }
    if (ed.id) await put(`/rooms/${ed.id}`, body)
    else await post('/rooms', body)
    toast(ed.id ? t('rooms.updated') : t('rooms.added'))
    ed.open = false
    load()
  } catch (e) { ed.error = errText(e) } finally { ed.busy = false }
}

// ---------- 删除（单个、批量） ----------
async function removeMany(ids) {
  try {
    await post('/rooms/delete', { ids })
    toast(t('rooms.deleted', { n: ids.length }))
    if (ids.includes(ed.id)) ed.open = false
  } finally { load() }
}

// ---------- 批量生成 ----------
const bt = reactive({ open: false, f: {}, plan: null, error: '', busy: false })
const example = computed(() => {
  const r = String(bt.f.room_from || 1).padStart(bt.f.room_digits || 2, '0')
  return String(bt.f.floor_from || 1) + r
})
function openBatch() {
  Object.assign(bt, { open: true, plan: null, error: '', f: { floor_from: 1, floor_to: 10, room_from: 1, room_to: 20, room_digits: 2, skip: '', building: '', type: '', existing: 'skip' } })
}
async function preview() {
  bt.error = ''
  bt.busy = true
  try { bt.plan = await post('/rooms/batch/preview', bt.f) } catch (e) { bt.error = errText(e); bt.plan = null } finally { bt.busy = false }
}
async function runBatch() {
  bt.error = ''
  bt.busy = true
  try {
    const p = await post('/rooms/batch', bt.f)
    toast(t('rooms.batch_done', { new: p.new, overwrite: p.overwrite }))
    bt.open = false
    load()
  } catch (e) { bt.error = errText(e) } finally { bt.busy = false }
}
</script>
