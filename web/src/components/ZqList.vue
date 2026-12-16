<template>
  <!-- 统一列表（配置列表、记录列表）：
       工具栏：搜索、筛选（有启用开关 toggle-key 时自动“全部 / 已启用 / 已停用”）、导入、导出、新建；
       勾选后工具栏换成批量操作条：启用 / 停用 / 删除 / 导出所选（表头全选只选当前页，当前页全选后可“选择全部 N 项”；翻页清掉勾选）；
       每行“编辑 / 删除”文字链接（有 @edit 时出现，中等宽度以下只显示图标；can-edit 返回 false 的行不能编辑），点行也是编辑；
       只有 #ops 插槽或只有删除（row-delete）时也显示操作列；
       删除前确认（只能用按钮关闭；可传 refs 检查引用：默认 refs-mode="block" 有引用的不能删除，列出位置和跳转链接；
       refs-mode="warn" 只提示“会一起删除 / 会失效”的配置，仍然可以删除）；
       导入：粘贴或选 CSV 文件，逐行校验，有一行错整批不导入（传 importer）；导出 CSV（浏览器下载）；
       表头排序（列声明 sortable）、分页（前端分页；server 模式由后端分页，翻页、搜索、筛选发事件给页面去查询）、表头吸顶、空状态；
       手机宽度默认仍是紧凑表格（次要列 hide: 'sm'，放不下时在卡片里横向滚动），cards 时每行一张卡片。
       标题前可带图标（icon），collapsible 时标题右侧最右边是圆形折叠按钮（状态按 collapse-key 记在浏览器里）。
       @row-click：整行可点（手型、Tab 能聚焦、回车 / 空格触发），不加操作列；有 @edit 时以 @edit 为准。
       默认文字单元格为空时显示“—”。
       列有两种写法：columns 声明（单元格默认显示文字，可用 #cell-<key> 插槽自定义；导出也用它），
       或 #head（表头 <th>）+ #row="{ row }"（一行的 <td>）插槽；两种可以混用，插槽列排在声明列后面。 -->
  <div class="card zl" :class="{ folded }">
    <div v-if="title" class="card-h">
      <div><h3><Icon v-if="icon" :name="icon" :size="18" class="ci" />{{ title }}</h3><p v-if="sub">{{ sub }}</p></div>
      <div v-if="$slots['title-actions'] || collapsible" class="hd-r">
        <slot name="title-actions" />
        <button v-if="collapsible" type="button" class="icon-btn fold" :aria-expanded="!folded" :title="$t(folded ? 'common.expand' : 'common.collapse')"
          :aria-label="$t(folded ? 'common.expand' : 'common.collapse')" @click="toggleFold"><Icon name="chevron-up" :size="16" /></button>
      </div>
    </div>

    <template v-if="folded" />
    <div v-else-if="picked.length" class="bulk" role="toolbar">
      <input type="checkbox" class="chk" :checked="allPicked" :indeterminate.prop="!allPicked" :aria-label="$t('list.pick_all')" @change="pickAll($event.target.checked)" />
      <i18n-t keypath="list.picked" tag="span" scope="global"><template #n><b>{{ picked.length }}</b></template></i18n-t>
      <!-- 当前页全选、筛选结果多于一页时可以“选择全部 N 项”（所有页）；全部选中后可“取消选择”。server 模式只能选当前页 -->
      <button v-if="allSelected" type="button" class="btn link" @click="picked = []">{{ $t('list.unpick_all') }}</button>
      <button v-else-if="canPickMore" type="button" class="btn link" @click="picked = [...allPickable]">{{ $t('list.pick_all_n', { n: allPickable.length }) }}</button>
      <span class="grow" />
      <button v-if="enableAction" type="button" class="btn" :class="{ busy: busy === 'enable' }" @click="runBulk('enable', enableAction)">{{ $t('list.enable') }}</button>
      <button v-if="disableAction" type="button" class="btn" @click="dis.open = true">{{ $t('list.disable') }}</button>
      <slot name="bulk" :picked="picked" :rows="pickedRows" />
      <button v-if="exportable" type="button" class="btn" @click="doExport(pickedRows)">{{ $t('list.export_picked') }}</button>
      <button v-if="deleteAction" type="button" class="btn danger" @click="askDelete(pickedRows)">{{ $t('list.delete') }}</button>
      <button type="button" class="btn ghost" @click="picked = []">{{ $t('common.cancel') }}</button>
    </div>
    <div v-else-if="showTools" class="tbl-tools">
      <div class="tt-l">
        <label v-if="searchable" class="search-box">
          <Icon name="search" :size="15" />
          <input v-model.trim="q" type="search" :placeholder="placeholder || $t('list.search')" :aria-label="$t('list.search')" @input="onSearchInput" @keyup.enter="emitSearch" @search="emitSearch" />
        </label>
        <Seg v-if="filterOpts.length" v-model="fv" :options="filterOpts" @change="onFilter" />
        <slot name="toolbar" />
        <!-- 手机宽度看不到表头：排序放在工具栏 -->
        <div v-if="cards && sortCols.length" class="zl-msort">
          <select class="sel" :value="sortState?.key || ''" :aria-label="$t('list.sort')" @change="setSort($event.target.value, sortState?.dir)">
            <option value="">{{ $t('list.sort_none') }}</option>
            <option v-for="c in sortCols" :key="c.key" :value="c.key">{{ c.label }}</option>
          </select>
          <button v-if="sortState" type="button" class="icon-btn" :title="$t(sortState.dir === 'asc' ? 'list.sort_asc' : 'list.sort_desc')" :aria-label="$t(sortState.dir === 'asc' ? 'list.sort_asc' : 'list.sort_desc')"
            @click="setSort(sortState.key, sortState.dir === 'asc' ? 'desc' : 'asc')"><Icon :name="sortIcon(sortState.dir)" :size="15" /></button>
        </div>
      </div>
      <div class="tt-r">
        <slot name="actions" :picked="picked" />
        <button v-if="showImport" type="button" class="btn zl-io" :title="$t('list.import')" @click="openImport"><Icon name="upload" :size="15" /><span class="t">{{ $t('list.import') }}</span></button>
        <button v-if="exportable" type="button" class="btn zl-io" :title="$t('list.export')" :disabled="!filtered.length" @click="doExport(sorted)"><Icon name="download" :size="15" /><span class="t">{{ $t('list.export') }}</span></button>
        <button v-if="addLabel" type="button" class="btn zl-add" @click="$emit('add')"><Icon name="plus" :size="15" />{{ addLabel }}</button>
      </div>
    </div>
    <slot v-if="!folded" name="before" />

    <div v-show="!folded" class="tbl-wrap zl-scroll" :class="{ cap: sticky, cards }">
      <table ref="tableEl" class="tbl zl-tbl" :class="{ click: rowClickable, cards, 'sel-on': selectable }">
        <thead><tr>
          <th v-if="selectable" class="ck"><input type="checkbox" class="chk" :checked="allPicked" :indeterminate.prop="somePicked" :disabled="!pickable.length" :aria-label="$t('list.pick_all')" @change="pickAll($event.target.checked)" /></th>
          <th v-for="c in shownCols" :key="c.key" :class="[c.class, c.hide && 'hide-' + c.hide]" :aria-sort="ariaSort(c)">
            <button v-if="c.sortable" type="button" class="zl-sort" :class="{ on: sortState?.key === c.key }" @click="clickSort(c)">
              {{ c.label }}<Icon :name="headIcon(c)" :size="12" />
            </button>
            <template v-else>{{ c.label }}</template>
          </th>
          <slot name="head" />
          <th v-if="hasOps" class="zl-opc">{{ $t('list.ops') }}</th>
        </tr></thead>
        <tbody>
          <tr v-for="row in pageRows" :key="row[rowKey]" :class="[rowCls(row), { picked: picked.includes(row[rowKey]), 'zl-ro': rowClickable && !clickable(row) }]"
            :tabindex="clickable(row) ? 0 : null" @click="rowClick(row, $event)" @keydown.enter.space="rowKey$(row, $event)">
            <td v-if="selectable" class="ck"><input v-model="picked" type="checkbox" class="chk" :value="row[rowKey]" :disabled="canPick ? !canPick(row) : false" :aria-label="$t('list.pick')" /></td>
            <td v-for="c in shownCols" :key="c.key" :class="[c.class, c.hide && 'hide-' + c.hide]">
              <slot :name="'cell-' + c.key" :row="row" :value="row[c.key]">{{ cellText(c, row) }}</slot>
            </td>
            <slot name="row" :row="row" />
            <td v-if="hasOps" class="zl-opc">
              <div class="zl-ops">
                <slot name="ops" :row="row" />
                <button v-if="editable(row)" type="button" class="btn link" :title="$t('common.edit')" :aria-label="$t('common.edit')" @click.stop="onEdit(row)"><Icon name="edit" :size="14" /><span class="t">{{ $t('common.edit') }}</span></button>
                <button v-if="rowDelete" type="button" class="btn link danger" :title="$t('common.delete')" :aria-label="$t('common.delete')" :disabled="canDelete ? !canDelete(row) : false" @click.stop="askDelete([row])"><Icon name="trash" :size="14" /><span class="t">{{ $t('common.delete') }}</span></button>
              </div>
            </td>
          </tr>
          <tr v-if="!loaded" class="zl-loading"><td colspan="99">{{ $t('common.loading') }}</td></tr>
          <tr v-else-if="!filtered.length" class="zl-empty">
            <td colspan="99">
              <Empty v-if="q || fv !== 'all'" icon="search" :title="$t('list.no_match')" :sub="$t('list.no_match_sub')" />
              <Empty v-else :icon="emptyIcon" :title="emptyText || $t('common.empty')" :sub="emptySub">
                <button v-if="addLabel" type="button" class="btn pri sm" @click="$emit('add')"><Icon name="plus" :size="14" />{{ addLabel }}</button>
              </Empty>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <slot v-if="!folded" name="after" />
    <div v-if="!folded && (totalN > 10 || pg > 1)" class="tbl-foot">
      <Pager v-model:page="pg" v-model:size="size" :total="totalN" @change="onPager" />
    </div>

    <!-- 删除确认：只能用按钮关闭。block 模式有引用的项不能删除，列出引用位置；warn 模式只列出会受影响的配置 -->
    <Modal :open="del.open" :title="delTitle" size="sm" @close="del.open = false">
      <div v-if="del.loading" class="muted">{{ $t('list.checking_refs') }}</div>
      <template v-else>
        <p v-if="delOk.length" class="zl-names">{{ delMessage }}</p>
        <Note v-if="delRefd.length" kind="warn" :title="delRefTitle">
          <div v-if="!warnMode" class="faint">{{ $t('list.ref_fix') }}</div>
          <ul class="zl-refs">
            <template v-for="x in delRefd" :key="x.id">
              <li v-for="(r, i) in x.refs.slice(0, 4)" :key="i">
                <b v-if="del.items.length > 1">{{ x.name }}：</b>
                <router-link v-if="r.to && String(r.to).startsWith('/')" :to="r.to" @click="del.open = false">{{ r.page }}</router-link>
                <a v-else-if="r.to" :href="r.to" target="_blank" rel="noopener">{{ r.page }}</a>
                <span v-else>{{ r.page }}</span>
                <template v-if="r.item"> › {{ r.item }}</template>
                <span v-if="r.note" class="faint">{{ $t('list.ref_note', { note: r.note }) }}</span>
              </li>
              <li v-if="x.refs.length > 4" class="faint">{{ $t('list.ref_more', { n: x.refs.length - 4 }) }}</li>
            </template>
          </ul>
        </Note>
      </template>
      <template #footer>
        <button type="button" class="btn ghost" @click="del.open = false">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn dg" :class="{ busy: del.busy }" :disabled="del.loading || !delOk.length" @click="confirmDelete">{{ delOkLabel }}</button>
      </template>
    </Modal>
    <!-- 停用确认 -->
    <Modal :open="dis.open" :title="$t('common.please_confirm')" size="sm" @close="dis.open = false">
      <p>{{ $t('list.disable_confirm', { n: picked.length }) }}</p>
      <template #footer>
        <button type="button" class="btn ghost" @click="dis.open = false">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn dg" :class="{ busy: busy === 'disable' }" @click="confirmDisable">{{ $t('list.disable') }}</button>
      </template>
    </Modal>
    <!-- 导入：粘贴或选文件，每行一条；有一行错整批不导入 -->
    <Drawer v-if="importer" :open="imp.open" icon="upload" :title="$t('list.import_title', { what: title || '' })" :sub="$t('list.import_sub')" @close="imp.open = false">
      <div class="form">
        <div class="fld">
          <label>{{ $t('list.import_cols') }}</label>
          <div class="zl-fmt mono">{{ impCols.map((c) => c.label + (c.required ? ' *' : '')).join(', ') }}</div>
          <div v-if="impExample" class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('list.import_example') }}<span class="mono">{{ impExample }}</span></span></div>
        </div>
        <div class="fld">
          <label :for="hid + '-f'">{{ $t('list.import_file') }}</label>
          <input :id="hid + '-f'" type="file" accept=".csv,.txt,text/csv,text/plain" class="inp" @change="readFile" />
        </div>
        <div class="fld" :class="{ 'has-err': imp.error }">
          <label :for="hid + '-t'" class="req">{{ $t('list.import_text') }}</label>
          <textarea :id="hid + '-t'" v-model="imp.text" class="inp mono" rows="9" spellcheck="false" :placeholder="impCols.map((c) => c.label).join(',')" @input="imp.error = ''" />
          <div class="err-t">{{ imp.error }}</div>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ impHint }}</span></div>
        </div>
        <!-- 可选：导入时替换现有数据（importer.replace 给出文字时出现；勾选后提示会删除原有的） -->
        <div v-if="importer.replace" class="fld">
          <label class="check-row"><input v-model="imp.replace" type="checkbox" class="chk" />{{ importer.replace.label }}</label>
          <Note v-if="imp.replace && importer.replace.warn" kind="warn">{{ importer.replace.warn }}</Note>
        </div>
      </div>
      <template #footer>
        <button type="button" class="btn ghost" @click="imp.open = false">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn pri" :class="{ busy: imp.busy }" @click="runImport">{{ $t('list.import') }}</button>
      </template>
    </Drawer>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, reactive, ref, useSlots, watch } from 'vue'
import Drawer from './Drawer.vue'
import Empty from './Empty.vue'
import Icon from './Icon.vue'
import Modal from './Modal.vue'
import Note from './Note.vue'
import Pager from './Pager.vue'
import Seg from './Seg.vue'
import { loadSize, saveSize } from '../pagesize'
import { useFold } from '../fold'
import { errText, t } from '../i18n'
import { toast, toastError } from '../toast'
import { markTable } from '../cardtables'
import { downloadText, parseCSV, toCSV } from '../csv'

const props = defineProps({
  rows: { type: Array, default: () => [] },
  rowKey: { type: String, default: 'id' },
  title: String,
  sub: String, // 标题下的说明
  // 列声明：[{ key, label, class, hide: 'sm' | 'md' | 'all'（不显示，只导出）, format: (value, row) => 文字, csv: (row) => 导出文字 | false（不导出）,
  //           sortable: true | 'num'（表头可排序；'num' 按数字比较，第一次点按降序）, sortBy: (row) => 排序用的值 }]
  columns: Array,
  placeholder: String,
  searchable: { type: Boolean, default: true },
  // 搜索：默认在行的所有字符串 / 数字 / 字符串数组字段里找；可以传函数 (row, q) => bool（q 已转小写）
  filter: Function,
  // 筛选：[{ value, label, test: (row) => bool, count }]，第一项一般是“全部”（value 'all'，不传 test）；server 模式不用 test，数量由 count 给出
  filters: Array,
  // 当前筛选值：初始筛选（如 filter-value="online"），或 v-model:filter-value 双向绑定
  filterValue: String,
  // 启用开关的字段名（如 'enabled'）：自动加“全部 / 已启用 / 已停用”筛选，停用的行变淡
  toggleKey: String,
  storeKey: { type: String, default: 'list' },
  selectable: { type: Boolean, default: true },
  canPick: Function, // 某行能否勾选
  rowClass: Function,
  nameKey: { type: [String, Function], default: 'name' }, // 删除确认里显示的名称：字段名或 (row) => 文字
  addLabel: String,
  emptyText: String,
  emptySub: String,
  emptyIcon: { type: String, default: 'list' },
  loaded: { type: Boolean, default: true },
  importable: Boolean, // 显示“导入”按钮：有 importer 时用内置导入，否则发出 import 事件由页面处理
  importButton: { type: Boolean, default: true }, // false：有 importer 时也不在工具栏显示“导入”（页面用 ref 的 openImport() 打开）
  exportable: Boolean, // 显示“导出”：有 @export 时交给页面，否则按列声明导出 CSV
  exportName: String, // 导出文件名（不带 .csv），默认用标题
  // 导出的列和顺序（与显示的列可以不同）：列的 key（取 columns 里的声明，含 hide: 'all' 的列），或 { key, label, csv } 对象
  exportColumns: Array,
  // 内置导入：{ columns: [{ key, label, required, check: (value, row) => 错误文字 | '', default }],
  //            unique: 字段名或 (row) => 值（重复时报错，默认第一列）,
  //            uniqueScope: 'all'（默认：与已有记录、本次其他行都不能重复）| 'batch'（只查本次内容里的重复，如“同 MAC 覆盖”的导入）,
  //            hint: 导入框底部的说明（不传按 uniqueScope 显示默认说明）, example: 示例行,
  //            replace: { label, warn }（可选：导入框里多一个“替换现有”勾选，save 的第二个参数 { replace } 告诉页面是否勾选）,
  //            save: async (rows, { replace }) => {} }
  importer: Object,
  // 批量操作：传入 (ids) => Promise；不传就不显示对应按钮
  enableAction: Function,
  disableAction: Function,
  deleteAction: Function,
  deleteMessage: Function, // (n, rows) => 确认文字
  // 引用检查：(row) => [{ page: '页面名', item: '引用它的配置', to: '/m/router/split', note: '一起删除' }]（可返回 Promise）
  refs: Function,
  // block（默认）：有引用的不能删除；warn：只在确认框里列出会受影响的配置，仍然可以删除（批量删除时也列出）
  refsMode: { type: String, default: 'block' },
  rowDelete: { type: Boolean, default: undefined }, // 每行显示“删除”：默认有 @edit 且有 delete-action 时显示
  canDelete: Function, // 某行能否删除
  canEdit: Function, // 某行能否编辑：返回 false 的行不显示“编辑”，点行也不打开
  // 排序：初始排序或 v-model:sort，{ key, dir: 'asc' | 'desc' }
  sort: Object,
  pageSize: Number, // 默认每页条数（10 / 20 / 50 / 100；浏览器里记过的优先）；server 模式用 v-model:page-size
  // 后端分页：rows 只是当前页，total 是总数；翻页发出 page 事件，搜索、筛选、排序发出 search / filter / sort 事件，由页面去查询
  server: Boolean,
  total: Number,
  page: Number, // 当前页（v-model:page）
  sticky: { type: Boolean, default: true }, // 表头吸顶（列表在自己的滚动区里，最高一屏）
  cards: { type: Boolean, default: false }, // 手机宽度每行显示成一张卡片（默认保留紧凑表格，次要列用 hide: 'sm'）
  icon: String, // 标题前的图标
  collapsible: Boolean, // 标题右侧显示折叠按钮
  collapseKey: String, // 折叠状态在浏览器里的记录名
  collapsed: Boolean, // 默认折叠
  // 以下是事件：写成 @edit / @export / @import / @row-click，组件据此决定显示与否
  onEdit: Function,
  onRowClick: Function, // 整行可点（不加操作列）；有 @edit 时以 @edit 为准
  onExport: Function,
  onImport: Function,
})
const emit = defineEmits(['add', 'page', 'update:page', 'update:pageSize', 'search', 'update:filterValue', 'filter', 'sort', 'update:sort'])
const { folded, toggle: toggleFold } = useFold(() => (props.collapsible ? props.collapseKey : ''), props.collapsed)
const slots = useSlots()
const hid = 'zl-' + Math.random().toString(36).slice(2, 8)

const q = ref('')
const fv = ref(props.filterValue || 'all')
const pg = ref(props.page || 1)
const size = ref(props.server && props.pageSize ? props.pageSize : loadSize(props.storeKey, props.pageSize || 10))
const picked = ref([])
const busy = ref('')
watch(() => props.filterValue, (v) => { if (v && v !== fv.value) { fv.value = v; pg.value = 1 } })
watch(() => props.page, (v) => { if (v && v !== pg.value) pg.value = v })
watch(() => props.pageSize, (v) => { if (props.server && v && v !== size.value) size.value = v })

// ---------- 列 ----------
const cols = computed(() => props.columns || [])
const shownCols = computed(() => cols.value.filter((c) => c.hide !== 'all'))
const rowDelete = computed(() => props.rowDelete ?? (!!props.onEdit && !!props.deleteAction))
const hasOps = computed(() => !!props.onEdit || rowDelete.value || !!slots.ops)
const editable = (row) => !!props.onEdit && (!props.canEdit || props.canEdit(row) !== false)
const showVal = (v) => (Array.isArray(v) ? v.join(' ') : v === true ? t('list.yes') : v === false ? t('list.no') : v ?? '')
// 默认文字单元格：空值（空字符串、null、undefined、空数组）统一显示“—”
const EMPTY = '—'
const cellText = (c, row) => {
  const v = c.format ? c.format(row[c.key], row) : showVal(row[c.key])
  return v === '' || v == null || v === '-' ? EMPTY : v
}
const rowCls = (row) => [props.rowClass ? props.rowClass(row) : '', props.toggleKey && !row[props.toggleKey] ? 'off' : '']
const nameOf = (row) => String((typeof props.nameKey === 'function' ? props.nameKey(row) : row[props.nameKey]) ?? row[props.rowKey] ?? '')
const showImport = computed(() => (props.importable || !!props.importer) && props.importButton)

// ---------- 搜索、筛选 ----------
const filterOpts = computed(() => {
  const list = props.filters || (props.toggleKey ? [
    { value: 'all', label: t('list.all') },
    { value: 'on', label: t('list.enabled'), test: (r) => !!r[props.toggleKey] },
    { value: 'off', label: t('list.disabled'), test: (r) => !r[props.toggleKey] },
  ] : [])
  if (props.server) return list
  return list.map((f) => ({ ...f, count: f.test ? props.rows.filter(f.test).length : props.rows.length }))
})
const textOf = (v) => (Array.isArray(v) ? v.join(' ') : typeof v === 'string' || typeof v === 'number' ? String(v) : '')
const filtered = computed(() => {
  if (props.server) return props.rows
  const f = filterOpts.value.find((x) => x.value === fv.value)
  let rows = f?.test ? props.rows.filter(f.test) : props.rows
  const k = q.value.toLowerCase()
  if (k) rows = rows.filter((r) => (props.filter ? props.filter(r, k) : Object.values(r).some((v) => textOf(v).toLowerCase().includes(k))))
  return rows
})
// 回到第一页（server 模式同时通知页面）
function firstPage() {
  pg.value = 1
  emit('update:page', 1)
}
// server 模式：输入停顿 400ms、回车或清空时发出 search 事件（同一个关键字不重复发）
let searchTimer = 0
let lastQ = ''
function emitSearch() {
  clearTimeout(searchTimer)
  if (!props.server || q.value === lastQ) return
  lastQ = q.value
  firstPage()
  emit('search', q.value)
}
function onSearchInput() {
  if (!props.server) { pg.value = 1; return }
  clearTimeout(searchTimer)
  searchTimer = setTimeout(emitSearch, 400)
}
onBeforeUnmount(() => clearTimeout(searchTimer))
function onFilter(v) {
  firstPage()
  emit('update:filterValue', v)
  emit('filter', v)
}

// ---------- 排序：点表头在“升序 / 降序 / 不排序”之间切换；数字列第一次点按降序 ----------
const sortCols = computed(() => shownCols.value.filter((c) => c.sortable))
const normSort = (s) => (s?.key ? { key: s.key, dir: s.dir === 'asc' ? 'asc' : 'desc' } : null)
const sortState = ref(normSort(props.sort))
watch(() => props.sort, (s) => { sortState.value = normSort(s) })
const sortIcon = (dir) => (dir === 'asc' ? 'arrow-up' : 'arrow-down')
// 表头箭头：当前排序列按方向；其他列悬停时显示第一次点击的方向
const headIcon = (c) => sortIcon(sortState.value?.key === c.key ? sortState.value.dir : c.sortable === 'num' ? 'desc' : 'asc')
const ariaSort = (c) => (!c.sortable ? null : sortState.value?.key === c.key ? (sortState.value.dir === 'asc' ? 'ascending' : 'descending') : 'none')
function setSort(key, dir) {
  const c = sortCols.value.find((x) => x.key === key)
  sortState.value = c ? { key, dir: dir || (c.sortable === 'num' ? 'desc' : 'asc') } : null
  emit('update:sort', sortState.value)
  if (props.server) { firstPage(); emit('sort', sortState.value) }
}
function clickSort(c) {
  const s = sortState.value
  const first = c.sortable === 'num' ? 'desc' : 'asc'
  if (s?.key !== c.key) setSort(c.key, first)
  else if (s.dir === first) setSort(c.key, first === 'asc' ? 'desc' : 'asc')
  else setSort('')
}
const sortVal = (c, row) => (c.sortBy ? c.sortBy(row) : row[c.key])
function compare(c, a, b) {
  const x = sortVal(c, a), y = sortVal(c, b)
  if (c.sortable === 'num' || (typeof x === 'number' && typeof y === 'number')) {
    const nx = Number(x), ny = Number(y)
    return (Number.isNaN(nx) ? -Infinity : nx) - (Number.isNaN(ny) ? -Infinity : ny) || 0
  }
  return String(x ?? '').localeCompare(String(y ?? ''), undefined, { numeric: true })
}
const sorted = computed(() => {
  const s = sortState.value
  const c = s && !props.server && cols.value.find((x) => x.key === s.key && x.sortable)
  if (!c) return filtered.value
  const d = s.dir === 'asc' ? 1 : -1
  return [...filtered.value].sort((a, b) => d * compare(c, a, b))
})

// ---------- 分页 ----------
const totalN = computed(() => (props.server ? props.total ?? props.rows.length : filtered.value.length))
const pageRows = computed(() => (props.server ? props.rows : sorted.value.slice((pg.value - 1) * size.value, pg.value * size.value)))
function onPager() {
  saveSize(props.storeKey, size.value)
  emit('update:page', pg.value)
  emit('update:pageSize', size.value)
  if (props.server) emit('page', { page: pg.value, size: size.value })
}
const showTools = computed(() => props.searchable || filterOpts.value.length || props.addLabel || showImport.value || props.exportable || !!slots.toolbar || !!slots.actions)

// ---------- 勾选：表头全选只选当前页（用户 2026-11-20 定）；当前页全选后批量栏可“选择全部 N 项”（筛选结果的所有页） ----------
// 翻页、改每页条数时清掉勾选（同邮箱），“已选”不会包含看不到的行
const canPickRow = (r) => !props.canPick || props.canPick(r)
const pickable = computed(() => pageRows.value.filter(canPickRow).map((r) => r[props.rowKey]))
const allPickable = computed(() => (props.server ? pickable.value : filtered.value.filter(canPickRow).map((r) => r[props.rowKey])))
const allPicked = computed(() => pickable.value.length > 0 && pickable.value.every((id) => picked.value.includes(id)))
const somePicked = computed(() => !allPicked.value && pickable.value.some((id) => picked.value.includes(id)))
const allSelected = computed(() => allPickable.value.length > pickable.value.length && allPickable.value.every((id) => picked.value.includes(id)))
const canPickMore = computed(() => allPicked.value && allPickable.value.length > pickable.value.length)
const pickedRows = computed(() => props.rows.filter((r) => picked.value.includes(r[props.rowKey])))
function pickAll(on) {
  const ids = pickable.value
  // 取消勾选：已经“选择全部”（含其他页）时全部取消，否则只取消当前页
  if (!on && allSelected.value) { picked.value = []; return }
  picked.value = on ? [...new Set([...picked.value, ...ids])] : picked.value.filter((id) => !ids.includes(id))
}
watch([pg, size], () => { picked.value = [] })
// 筛选结果变化（搜索、筛选、数据刷新）后去掉看不到的勾选，批量操作只作用在看得到的行；当前页超出范围时回到最后一页
watch(filtered, (rows) => {
  const ids = new Set(rows.map((r) => r[props.rowKey]))
  if (picked.value.some((id) => !ids.has(id))) picked.value = picked.value.filter((id) => ids.has(id))
  if (props.server) return
  const pages = Math.max(1, Math.ceil(rows.length / size.value))
  if (pg.value > pages) pg.value = pages
})

// 点行 = 编辑（有 @edit 时；can-edit 返回 false 的行不打开），没有 @edit 时为 @row-click；
// 点在勾选框、开关、按钮、链接、输入框等上面时不算
const rowClickable = computed(() => !!props.onEdit || !!props.onRowClick)
const clickable = (row) => (props.onEdit ? editable(row) : !!props.onRowClick)
function rowClick(row, e) {
  if (!clickable(row) || e.target.closest('button, a, input, label, select, textarea, [data-stop], .sw')) return
  if (props.onEdit) props.onEdit(row)
  else props.onRowClick(row)
}
// 键盘：行获得焦点时回车 / 空格（焦点在行内的控件上时由控件自己处理）
function rowKey$(row, e) {
  if (e.target !== e.currentTarget) return
  e.preventDefault()
  rowClick(row, e)
}

// ---------- 批量启用 / 停用 ----------
const dis = reactive({ open: false })
async function runBulk(kind, fn) {
  busy.value = kind
  try {
    await fn([...picked.value])
    picked.value = []
  } catch (e) { toastError(e) } finally { busy.value = '' }
}
async function confirmDisable() {
  await runBulk('disable', props.disableAction)
  dis.open = false
}

// ---------- 删除（单行、批量）：先查引用 ----------
const warnMode = computed(() => props.refsMode === 'warn')
const del = reactive({ open: false, loading: false, busy: false, items: [] })
// 可以删除的项：warn 模式全部可以删，block 模式跳过有引用的
const delOk = computed(() => (warnMode.value ? del.items : del.items.filter((x) => !x.refs.length)))
const delRefd = computed(() => del.items.filter((x) => x.refs.length))
const delTitle = computed(() => (del.items.length > 1 ? t('list.delete_many_title', { n: del.items.length }) : t('list.delete_title')))
const delMessage = computed(() => {
  const ok = delOk.value
  if (props.deleteMessage) return props.deleteMessage(ok.length, ok.map((x) => x.row))
  if (del.items.length === 1) return t('list.delete_one', { name: ok[0].name })
  const names = ok.slice(0, 6).map((x) => x.name).join(t('list.sep'))
  return t(ok.length > 6 ? 'list.delete_some_more' : 'list.delete_some', { names, n: ok.length })
})
const delRefTitle = computed(() => {
  if (warnMode.value) return t('list.ref_affected')
  return del.items.length === 1 ? t('list.ref_in_use', { name: delRefd.value[0]?.name }) : t('list.ref_skipped', { n: delRefd.value.length })
})
const delOkLabel = computed(() => {
  if (warnMode.value) return t('list.delete')
  if (del.items.length === 1 && delRefd.value.length) return t('list.cannot_delete')
  if (delRefd.value.length && delOk.value.length) return t('list.delete_rest', { n: delOk.value.length })
  return t('list.delete')
})
async function askDelete(rows) {
  if (!props.deleteAction || !rows.length) return
  Object.assign(del, { open: true, busy: false, loading: !!props.refs, items: rows.map((row) => ({ id: row[props.rowKey], row, name: nameOf(row), refs: [] })) })
  if (!props.refs) return
  try {
    const all = await Promise.all(del.items.map((x) => Promise.resolve().then(() => props.refs(x.row)).catch(() => [])))
    all.forEach((r, i) => { del.items[i].refs = r || [] })
  } finally { del.loading = false }
}
async function confirmDelete() {
  const ids = delOk.value.map((x) => x.id)
  del.busy = true
  try {
    await props.deleteAction(ids)
    // 这次确认框里的项（删掉的和因被引用跳过的）都取消勾选
    const done = new Set(del.items.map((x) => x.id))
    picked.value = picked.value.filter((id) => !done.has(id))
    del.open = false
  } catch (e) { toastError(e) } finally { del.busy = false }
}

// ---------- 导出 CSV ----------
const exportCols = computed(() => {
  if (props.exportColumns) return props.exportColumns.map((x) => (typeof x === 'string' ? cols.value.find((c) => c.key === x) || { key: x, label: x } : x))
  if (cols.value.length) return cols.value.filter((c) => c.csv !== false && c.label)
  const first = props.rows[0]
  return first ? Object.keys(first).filter((k) => !k.startsWith('_')).map((k) => ({ key: k, label: k })) : []
})
function doExport(rows) {
  if (props.onExport) { props.onExport(rows); return }
  const cs = exportCols.value
  const val = (c, r) => String(typeof c.csv === 'function' ? c.csv(r) : c.format ? c.format(r[c.key], r) : showVal(r[c.key]))
  const data = [cs.map((c) => c.label), ...rows.map((r) => cs.map((c) => val(c, r)))]
  const name = (props.exportName || props.title || props.storeKey).replace(/\s+/g, '') + '.csv'
  downloadText(name, toCSV(data), 'text/csv')
  toast(t('list.exported', { n: rows.length, name }))
}

// ---------- 导入 ----------
const imp = reactive({ open: false, text: '', error: '', busy: false, replace: false })
const impCols = computed(() => props.importer?.columns || [])
const impBatch = computed(() => props.importer?.uniqueScope === 'batch')
const impHint = computed(() => props.importer?.hint || t(impBatch.value ? 'list.import_hint_batch' : 'list.import_hint'))
const impExample = computed(() => {
  if (props.importer?.example) return props.importer.example
  const r = props.rows[0]
  return r ? impCols.value.map((c) => showVal(r[c.key])).join(',') : ''
})
function openImport() {
  if (!props.importer) { props.onImport?.(); return }
  Object.assign(imp, { open: true, text: '', error: '', busy: false, replace: false })
}
function readFile(e) {
  const f = e.target.files?.[0]
  if (!f) return
  const r = new FileReader()
  r.onload = () => { imp.text = String(r.result).replace(/^﻿/, ''); imp.error = '' }
  r.readAsText(f)
}
// 逐行校验：必填、格式（check）、重复（默认与已有记录或本次其他行比较，uniqueScope 'batch' 只比较本次的行）；有一行错就整批不导入
function checkImport(lines) {
  const cs = impCols.value
  const u = props.importer.unique ?? cs[0].key
  const keyOf = (r) => String(typeof u === 'function' ? u(r) : r[u] ?? '').trim()
  const seen = new Set(impBatch.value ? [] : props.rows.map(keyOf))
  const out = [], errs = []
  lines.forEach((cells, n) => {
    const row = {}
    cs.forEach((c, i) => {
      const v = (cells[i] ?? '').trim()
      row[c.key] = !v && c.default != null ? String(c.default) : v
    })
    let e = ''
    for (const c of cs) {
      const v = row[c.key]
      if (c.required && !v) { e = t('list.import_required', { label: c.label }); break }
      if (v && c.check) { e = c.check(v, row) || ''; if (e) break }
    }
    const k = keyOf(row)
    if (!e && k && seen.has(k)) e = t(impBatch.value ? 'list.import_dup_batch' : 'list.import_dup', { v: k })
    if (e) errs.push(t('list.import_line', { n: n + 1, e }))
    else { if (k) seen.add(k); out.push(row) }
  })
  return { out, errs }
}
async function runImport() {
  const cs = impCols.value
  let lines = parseCSV(imp.text)
  if (!lines.length) { imp.error = t('list.import_empty'); return }
  // 第一行是表头时跳过
  const h = (lines[0][0] || '').replace(/\s*\*$/, '').trim().toLowerCase()
  if (h && (h === String(cs[0].label).toLowerCase() || h === String(cs[0].key).toLowerCase())) lines = lines.slice(1)
  if (!lines.length) { imp.error = t('list.import_only_head'); return }
  const { out, errs } = checkImport(lines)
  if (errs.length) {
    const more = errs.length > 3 ? [t('list.import_more', { n: errs.length - 3 })] : []
    imp.error = [...errs.slice(0, 3), ...more].join(t('list.sep2')) + t('list.import_none')
    return
  }
  imp.busy = true
  try {
    await props.importer.save(out, { replace: !!props.importer.replace && imp.replace })
    imp.open = false
    toast(t('list.imported', { n: out.length }))
  } catch (e) { imp.error = errText(e) } finally { imp.busy = false }
}

// ---------- 手机卡片：单元格写上列名 ----------
const tableEl = ref(null)
const mark = () => nextTick(() => { if (props.cards && tableEl.value) markTable(tableEl.value) })
onMounted(mark)
onUpdated(mark)

defineExpose({ picked, clear: () => { picked.value = [] }, askDelete, exportRows: doExport, openImport })
</script>
