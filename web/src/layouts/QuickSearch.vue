<template>
  <!-- 顶栏快速搜索：按 IP / MAC / 终端名找终端，也能按名称找页面；“/” 或 Ctrl+K 聚焦，方向键选择，回车打开 -->
  <div class="zq-qs">
    <label class="zq-qs-box">
      <Icon name="search" :size="14" />
      <input ref="inp" v-model="q" :placeholder="$t('shell.search_ph')" :aria-label="$t('shell.search')" autocomplete="off" spellcheck="false"
        role="combobox" aria-controls="zq-qs-list" :aria-expanded="open" :aria-activedescendant="open && results.length ? 'zq-qs-' + act : null"
        @focus="openPop" @input="act = 0; openPop()" @keydown="onKey" @blur="onBlur" />
      <span class="kbd">/</span>
    </label>
    <button type="button" class="icon-btn zq-qs-mbtn" :aria-label="$t('shell.search')" @click="openFull"><Icon name="search" /></button>

    <!-- 电脑：输入框下方的结果面板 -->
    <div v-if="open && !full" class="zq-qs-pop" role="listbox" id="zq-qs-list" @mousedown.prevent>
      <div class="zq-qs-list"><QsList /></div>
      <div class="zq-qs-foot">
        <span><span class="kbd">↑</span><span class="kbd">↓</span>{{ $t('shell.kb_select') }}</span>
        <span><span class="kbd">Enter</span>{{ $t('shell.kb_open') }}</span>
        <span><span class="kbd">Esc</span>{{ $t('shell.kb_close') }}</span>
        <span class="zq-qs-foot-r"><span class="kbd">/</span>{{ $t('shell.or') }}<span class="kbd">Ctrl</span><span class="kbd">K</span>{{ $t('shell.kb_focus') }}</span>
      </div>
    </div>

    <!-- 手机：全屏搜索 -->
    <div v-if="full" class="zq-qs-full" role="dialog" :aria-label="$t('shell.search')">
      <div class="zq-qs-fh">
        <label class="zq-qs-box">
          <Icon name="search" :size="14" />
          <input ref="finp" v-model="q" :placeholder="$t('shell.search_ph')" :aria-label="$t('shell.search')" autocomplete="off" spellcheck="false"
            @input="act = 0" @keydown="onKey" />
        </label>
        <button type="button" class="btn ghost" @click="closeFull">{{ $t('common.cancel') }}</button>
      </div>
      <div class="zq-qs-list"><QsList /></div>
    </div>
  </div>
</template>

<script setup>
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import { get } from '../api'
import { session } from '../session'
import { t } from '../i18n'
import { ifaceText } from '../alertfmt'

const props = defineProps({ pages: { type: Array, default: () => [] } })
const router = useRouter()
const q = ref('')
const open = ref(false)
const full = ref(false)
const act = ref(0)
const inp = ref(null)
const finp = ref(null)

// 终端列表来自路由系统模块（系统模块，出厂预装）；打开搜索时读取，15 秒内不重复读
const clients = ref([])
let loadedAt = 0
async function loadClients() {
  if (!session.modules.some((m) => m.name === 'router') || Date.now() - loadedAt < 15000) return
  loadedAt = Date.now()
  try { clients.value = await get('/m/router/clients') } catch { clients.value = [] }
}

const TYPE_ICON = { phone: 'phone', tablet: 'phone', computer: 'laptop', tv: 'tv', camera: 'camera', printer: 'printer', console: 'device-desktop', network: 'switch', iot: 'devices' }
const hex = (s) => s.toLowerCase().replace(/[^0-9a-f]/g, '')
const clientName = (c) => c.alias || c.hostname || c.vendor || c.mac

const results = computed(() => {
  const s = q.value.trim()
  if (!s) return []
  const low = s.toLowerCase()
  const qh = hex(s)
  const isIP = /^[\d.]+$/.test(s)
  const macLike = qh.length >= 2 && /^[0-9a-f:\-.\s]+$/i.test(s)
  const terms = clients.value.filter((c) => (isIP && (c.ip || '').includes(s))
    || (macLike && hex(c.mac || '').includes(qh))
    || [c.alias, c.hostname, c.vendor].some((x) => x && x.toLowerCase().includes(low))).slice(0, 6)
    .map((c) => ({ kind: 'client', c }))
  const pages = props.pages.filter((p) => p.title.toLowerCase().includes(low)).slice(0, 5).map((p) => ({ kind: 'page', p }))
  return [...terms, ...pages]
})
watch(results, (r) => { if (act.value >= r.length) act.value = Math.max(0, r.length - 1) })

// 命中文字高亮：拆成片段渲染，不拼 HTML
function parts(text, k) {
  text = String(text || '')
  const low = text.toLowerCase()
  k = (k || '').toLowerCase()
  const j = k ? low.indexOf(k) : -1
  if (j < 0) return [text]
  return [text.slice(0, j), h('mark', text.slice(j, j + k.length)), text.slice(j + k.length)]
}

// 结果列表（电脑面板和手机全屏共用）
function QsList() {
  const s = q.value.trim()
  if (!s) return h('div', { class: 'zq-qs-empty' }, t('shell.search_hint'))
  if (!results.value.length) return h('div', { class: 'zq-qs-empty' }, t('shell.search_none', { q: s }))
  const out = []
  let sec = ''
  results.value.forEach((r, i) => {
    const title = r.kind === 'client' ? t('shell.sec_clients') : t('shell.sec_pages')
    if (title !== sec) { sec = title; out.push(h('div', { class: 'zq-qs-sec' }, title)) }
    const attrs = {
      class: ['zq-qs-it', { act: i === act.value }], role: 'option', id: 'zq-qs-' + i, 'aria-selected': i === act.value,
      onMousemove: () => { act.value = i }, onClick: () => pick(i),
    }
    if (r.kind === 'client') {
      const c = r.c
      out.push(h('div', attrs, [
        h('span', { class: 'ico' }, h(Icon, { name: TYPE_ICON[c.type] || 'devices', size: 18 })),
        h('span', { class: 'tx' }, [
          h('b', parts(clientName(c), /^[\d.]+$/.test(s) || /^[0-9a-f:\-.\s]+$/i.test(s) ? '' : s)),
          h('small', [h('span', { class: 'mono' }, parts(c.ip, /^[\d.]+$/.test(s) ? s : '')), ' · ', h('span', { class: 'mono' }, c.mac), c.iface ? ' · ' + ifaceText(c.iface) : '']),
        ]),
        h('span', { class: 'st' }, [h('span', { class: ['dot', c.online ? 'ok' : 'off'] }), c.online ? t('shell.online') : t('shell.offline')]),
      ]))
    } else {
      out.push(h('div', attrs, [
        h('span', { class: 'ico' }, h(Icon, { name: r.p.icon || 'file-text', size: 18 })),
        h('span', { class: 'tx' }, [h('b', parts(r.p.title, s)), h('small', t('shell.page'))]),
      ]))
    }
  })
  return out
}

function pick(i) {
  const r = results.value[i]
  if (!r) return
  closeAll()
  if (r.kind === 'client') router.push({ path: '/m/router/client', query: { mac: r.c.mac } })
  else router.push(r.p.path)
}

function openPop() { open.value = true; loadClients() }
function onBlur() { open.value = false }
function closeAll() {
  open.value = false
  full.value = false
  q.value = ''
  inp.value?.blur()
  document.body.classList.remove('zq-lock')
}
async function openFull() {
  full.value = true
  act.value = 0
  document.body.classList.add('zq-lock')
  loadClients()
  await nextTick()
  finp.value?.focus()
}
function closeFull() { full.value = false; document.body.classList.remove('zq-lock') }

function onKey(e) {
  const n = results.value.length
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (n) act.value = (act.value + (e.key === 'ArrowDown' ? 1 : -1) + n) % n
  } else if (e.key === 'Enter') {
    e.preventDefault()
    pick(act.value)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    if (full.value) closeFull()
    else if (q.value && open.value) open.value = false
    else { open.value = false; inp.value?.blur() }
  }
}
// 当前选中的结果滚动到可见处
watch(act, async () => { await nextTick(); document.getElementById('zq-qs-' + act.value)?.scrollIntoView({ block: 'nearest' }) })

// “/” 或 Ctrl+K：聚焦搜索（正在输入时不拦截“/”）
function onGlobalKey(e) {
  const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '') || document.activeElement?.isContentEditable
  const ctrlK = (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k'
  if (!ctrlK && (e.key !== '/' || typing)) return
  e.preventDefault()
  if (matchMedia('(max-width: 760px)').matches) openFull()
  else { inp.value?.focus(); inp.value?.select() }
}
onMounted(() => document.addEventListener('keydown', onGlobalKey))
onBeforeUnmount(() => { document.removeEventListener('keydown', onGlobalKey); document.body.classList.remove('zq-lock') })
</script>
