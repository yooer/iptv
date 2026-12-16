<template>
  <!-- 日期范围选择：快捷选项 + 月历点选起止日期；值为本地日期 YYYY-MM-DD，空表示不限。
       不用浏览器自带的日期框（格式随浏览器语言变化，手机上也不统一）。
       加 time 属性时可再选时刻（v-model:from-time / to-time，HH:mm，空表示整天）：点选日期、填时刻后点“确定”生效。 -->
  <div ref="root" class="zq-dr">
    <button type="button" class="sel zq-dr-btn" :class="{ active: open }" :aria-expanded="open" @click="toggle">
      <Icon name="calendar" :size="15" class="faint" />
      <span class="num">{{ label }}</span>
    </button>
    <div v-if="open" class="zq-dr-pop">
      <div class="zq-dr-quick">
        <button v-for="q in quicks" :key="q" type="button" class="zq-dr-q" :class="{ active: quickActive(q) }" @click="pickQuick(q)">{{ $t('daterange.' + q) }}</button>
      </div>
      <div class="zq-dr-cal">
        <div class="zq-dr-head">
          <button type="button" class="icon-btn sm" :aria-label="$t('common.prev')" @click="shift(-1)"><Icon name="chevron-left" :size="16" /></button>
          <b class="num">{{ view.y }}-{{ pad(view.m + 1) }}</b>
          <button type="button" class="icon-btn sm" :aria-label="$t('common.next')" @click="shift(1)"><Icon name="chevron-right" :size="16" /></button>
        </div>
        <div class="zq-dr-grid">
          <span v-for="w in weekdays" :key="w" class="zq-dr-wd">{{ w }}</span>
          <button v-for="d in days" :key="d.key" type="button" class="zq-dr-day num" :disabled="!d.date || d.date > today"
            :class="{ in: inRange(d.date), edge: d.date && (d.date === lo || d.date === hi), today: d.date === today }" @click="pickDay(d.date)">{{ d.n }}</button>
        </div>
        <div class="zq-dr-tip">{{ first ? $t('daterange.pick_end') : $t('daterange.pick_start') }}</div>
        <template v-if="time">
          <div class="zq-dr-times">
            <label>{{ $t('daterange.start_time') }}<input v-model.trim="draft.ft" class="inp num" :class="{ err: !timeOK(draft.ft) }" maxlength="5" placeholder="00:00" /></label>
            <label>{{ $t('daterange.end_time') }}<input v-model.trim="draft.tt" class="inp num" :class="{ err: !timeOK(draft.tt) }" maxlength="5" placeholder="23:59" /></label>
          </div>
          <div class="zq-dr-foot">
            <span class="zq-dr-tip">{{ $t('daterange.time_hint') }}</span>
            <button type="button" class="btn pri sm" :disabled="!draftOK" @click="apply">{{ $t('daterange.ok') }}</button>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import Icon from './Icon.vue'
import { locale, t } from '../i18n'

const props = defineProps({
  from: { type: String, default: '' },
  to: { type: String, default: '' },
  time: { type: Boolean, default: false }, // 可选时刻
  fromTime: { type: String, default: '' }, // HH:mm，空为 00:00
  toTime: { type: String, default: '' }, // HH:mm（含这一分钟），空为当天结束
})
const emit = defineEmits(['update:from', 'update:to', 'update:fromTime', 'update:toTime', 'change'])
const QUICK = ['all', 'today', 'yesterday', 'd7', 'd30', 'month']
const quicks = computed(() => (props.time ? [...QUICK, 'custom'] : QUICK))

const pad = (n) => String(n).padStart(2, '0')
const fmt = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
const ago = (n) => { const d = new Date(); d.setDate(d.getDate() - n); return fmt(d) }
const today = fmt(new Date())

const open = ref(false)
const root = ref(null)
const first = ref('') // 月历上已点的第一个日期
const now = new Date()
const view = reactive({ y: now.getFullYear(), m: now.getMonth() })

function range(q) {
  const d = new Date()
  switch (q) {
    case 'today': return [today, today]
    case 'yesterday': return [ago(1), ago(1)]
    case 'd7': return [ago(6), today]
    case 'd30': return [ago(29), today]
    case 'month': return [`${d.getFullYear()}-${pad(d.getMonth() + 1)}-01`, today]
    default: return ['', '']
  }
}
const hasTime = () => props.time && (props.fromTime || props.toTime)
const matchQuick = (q) => { const [a, b] = range(q); return !hasTime() && a === props.from && b === props.to }
const quickActive = (q) => {
  if (first.value) return false
  if (q === 'custom') return !QUICK.some(matchQuick)
  return matchQuick(q)
}
const label = computed(() => {
  const q = QUICK.find(matchQuick)
  if (q) return t('daterange.' + q)
  const a = [props.from, props.time && props.from ? props.fromTime : ''].filter(Boolean).join(' ')
  const b = [props.to, props.time && props.to ? props.toTime : ''].filter(Boolean).join(' ')
  if (a === b) return a
  return `${a || '…'} ${t('daterange.to')} ${b || '…'}`
})

// 选时刻时先改草稿，点“确定”才生效
const draft = reactive({ from: '', to: '', ft: '', tt: '' })
const timeOK = (v) => !v || /^([01]\d|2[0-3]):[0-5]\d$/.test(v)
const draftOK = computed(() => timeOK(draft.ft) && timeOK(draft.tt) && !(draft.from && draft.from === draft.to && draft.ft && draft.tt && draft.ft > draft.tt))

function set(a, b, ft = '', tt = '') {
  emit('update:from', a)
  emit('update:to', b)
  if (props.time) {
    emit('update:fromTime', a ? ft : '')
    emit('update:toTime', b ? tt : '')
  }
  emit('change')
  first.value = ''
  open.value = false
}
function pickQuick(q) {
  if (q === 'custom') {
    first.value = ''
    if (!draft.from) Object.assign(draft, { from: today, to: today })
    return
  }
  set(...range(q))
}
function pickDay(d) {
  if (!d) return
  if (!first.value) { first.value = d; return }
  const [a, b] = first.value < d ? [first.value, d] : [d, first.value]
  if (!props.time) { set(a, b); return }
  Object.assign(draft, { from: a, to: b })
  first.value = ''
}
const apply = () => { if (draftOK.value) set(draft.from, draft.to, draft.from ? draft.ft : '', draft.to ? draft.tt : '') }

// 月历：以星期日开头，前面补空格
const weekdays = computed(() => {
  const f = new Intl.DateTimeFormat(locale(), { weekday: 'narrow' })
  return [0, 1, 2, 3, 4, 5, 6].map((i) => f.format(new Date(2026, 10, 1 + i))) // 2026-11-01 是星期日
})
const days = computed(() => {
  const start = new Date(view.y, view.m, 1).getDay()
  const n = new Date(view.y, view.m + 1, 0).getDate()
  const out = []
  for (let i = 0; i < start; i++) out.push({ key: 'b' + i })
  for (let i = 1; i <= n; i++) out.push({ key: i, n: i, date: `${view.y}-${pad(view.m + 1)}-${pad(i)}` })
  return out
})
const lo = computed(() => first.value || (props.time ? draft.from : props.from))
const hi = computed(() => (first.value ? first.value : props.time ? draft.to : props.to))
const inRange = (d) => d && lo.value && hi.value && d >= lo.value && d <= hi.value
function shift(n) {
  const d = new Date(view.y, view.m + n, 1)
  view.y = d.getFullYear()
  view.m = d.getMonth()
}

function toggle() {
  open.value = !open.value
  first.value = ''
  if (open.value) {
    Object.assign(draft, { from: props.from, to: props.to, ft: props.fromTime, tt: props.toTime })
    const d = props.to ? new Date(props.to + 'T00:00:00') : new Date()
    view.y = d.getFullYear()
    view.m = d.getMonth()
  }
}
const outside = (e) => { if (open.value && root.value && !root.value.contains(e.target)) { open.value = false; first.value = '' } }
onMounted(() => document.addEventListener('mousedown', outside))
onBeforeUnmount(() => document.removeEventListener('mousedown', outside))
</script>

<style scoped>
.zq-dr { position: relative; display: inline-block; vertical-align: middle; }
.zq-dr-btn { display: inline-flex; align-items: center; gap: 6px; min-width: 150px; text-align: left; }
.zq-dr-btn.active { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
.zq-dr-pop {
  position: absolute; z-index: 60; top: 100%; left: 0; margin-top: 4px; display: flex; min-width: 380px;
  background: var(--surface); border: 1px solid var(--card-bd); border-radius: var(--r-lg); box-shadow: var(--shadow-pop); animation: zq-pop .12s ease;
}
.zq-dr-quick { display: flex; flex-direction: column; gap: 2px; min-width: 96px; padding: 8px; border-right: 1px solid var(--line); }
.zq-dr-q { padding: 6px 10px; border: 0; border-radius: var(--r-sm); background: none; color: var(--text); font-size: var(--fs-13); text-align: left; white-space: nowrap; }
.zq-dr-q:hover { background: var(--surface-2); }
.zq-dr-q.active { background: var(--accent-soft); color: var(--accent); font-weight: 600; }
.zq-dr-cal { flex: 1; padding: 8px 12px 10px; }
.zq-dr-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
.zq-dr-grid { display: grid; grid-template-columns: repeat(7, 34px); gap: 2px 0; }
.zq-dr-wd { padding: 4px 0; text-align: center; font-size: var(--fs-12); color: var(--text-3); }
.zq-dr-day { height: 30px; border: 0; border-radius: 0; background: none; color: var(--text); font-size: var(--fs-13); }
.zq-dr-day:not(:disabled):hover { background: var(--surface-2); border-radius: var(--r-sm); }
.zq-dr-day:disabled { color: var(--border-strong); cursor: default; }
.zq-dr-day.today { font-weight: 700; color: var(--accent); }
.zq-dr-day.in { background: var(--accent-soft); }
.zq-dr-day.edge { background: var(--accent); color: var(--accent-ink); border-radius: var(--r-sm); }
.zq-dr-tip { margin-top: 6px; font-size: var(--fs-12); color: var(--text-3); }
.zq-dr-times { display: flex; gap: 8px; margin-top: 8px; }
.zq-dr-times label { flex: 1; display: flex; flex-direction: column; gap: 2px; font-size: var(--fs-12); color: var(--text-3); }
.zq-dr-times .inp { width: 100%; }
.zq-dr-foot { display: flex; align-items: center; gap: 8px; margin-top: 8px; }
.zq-dr-foot .zq-dr-tip { margin: 0; flex: 1; }
@media (max-width: 760px) {
  .zq-dr-pop { position: fixed; left: 8px; right: 8px; top: auto; min-width: 0; flex-direction: column; }
  .zq-dr-quick { flex-direction: row; flex-wrap: wrap; border-right: 0; border-bottom: 1px solid var(--line); }
  .zq-dr-grid { grid-template-columns: repeat(7, 1fr); }
}
</style>
