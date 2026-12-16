<template>
  <!-- 页面内第二栏：当前一级菜单的二级菜单（分组小标题 + 图标）；顶部搜索全部菜单（结果按一级菜单分组）；
       底部版本号、导出诊断信息、检查更新；手机上是全屏列表 -->
  <aside class="zq-subnav" :class="{ mshow: mobileOpen }" :aria-label="$t('shell.sub_menu')">
    <div class="zq-sn-mhead">
      <b>{{ nav.title }}</b>
      <button type="button" class="icon-btn" :aria-label="$t('common.close')" @click="close"><Icon name="x" /></button>
    </div>
    <label class="zq-sn-search">
      <Icon name="search" :size="14" />
      <input ref="qEl" v-model="q" :placeholder="$t('shell.menu_search')"
        :aria-label="$t('shell.page_search')" autocomplete="off" @keydown="onSearchKey" />
    </label>
    <nav ref="listEl" class="zq-sn-list" @keydown="onListKey">
      <!-- 没有输入：当前一级菜单的二级项；输入关键字：搜索全部一级菜单，按一级菜单分组（当前的排最前） -->
      <template v-if="!searching">
        <template v-for="s in nav.sections" :key="s.key">
          <div v-if="s.title" class="zq-sn-sec">{{ s.title }}</div>
          <router-link v-for="it in s.items" :key="it.path" :to="it.path" class="zq-sn-it" :class="{ on: it.path === path }"
            :aria-current="it.path === path ? 'page' : null" @click="close">
            <Icon :name="it.icon" :size="18" /><span class="trunc">{{ it.title }}</span>
          </router-link>
        </template>
      </template>
      <template v-else>
        <template v-for="g in found" :key="g.key">
          <div class="zq-sn-grp"><Icon :name="g.icon" :size="14" /><span class="trunc">{{ g.title }}</span></div>
          <router-link v-for="it in g.items" :key="it.path" :to="it.path" class="zq-sn-it" :class="{ on: it.path === path }"
            :aria-current="it.path === path ? 'page' : null" @click="pick">
            <Icon :name="it.icon" :size="18" />
            <span class="trunc"><template v-for="(p, i) in mark(it.title)" :key="i"><mark v-if="p.m">{{ p.t }}</mark><template v-else>{{ p.t }}</template></template><small v-if="it.sec" class="zq-sn-in">{{ it.sec }}</small></span>
          </router-link>
        </template>
        <div v-if="!found.length" class="zq-sn-empty">{{ $t('shell.page_none', { q }) }}</div>
      </template>
    </nav>
    <div class="zq-sn-foot">
      <span v-if="version" :title="versionTitle || null">{{ $t('shell.version', { v: version }) }}</span>
      <span v-if="canUpgrade" class="zq-sn-links">
        <a :href="bundleURL" download @click="close">{{ $t('shell.export_diag') }}</a><span aria-hidden="true">·</span>
        <router-link to="/system/upgrade" @click="close">{{ $t('shell.check_update') }}</router-link>
      </span>
    </div>
  </aside>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'

// menu：全部一级菜单（搜索用）；nav：当前一级菜单
const props = defineProps({ nav: { type: Object, required: true }, menu: { type: Array, default: () => [] }, path: String, version: String, versionTitle: String, canUpgrade: Boolean, mobileOpen: Boolean })
const emit = defineEmits(['update:mobileOpen'])
const router = useRouter()
const q = ref('')
const qEl = ref(null)
const listEl = ref(null)
// 诊断包（与日志中心“下载诊断包”同一个接口）
const bundleURL = new URL('api/system/diag/bundle', document.baseURI).href

// 换一级菜单时清空搜索
watch(() => props.nav.key, () => { q.value = '' })

const key = computed(() => q.value.trim().toLowerCase())
const searching = computed(() => !!key.value)
// 搜索全部一级菜单：页面名或所在小组名包含关键字；只有一个入口的一级菜单（如概览）按一级菜单名匹配
const found = computed(() => {
  const k = key.value
  if (!k) return []
  const has = (s) => !!s && s.toLowerCase().includes(k)
  const navs = props.menu.length ? props.menu : [props.nav]
  const out = []
  for (const n of navs) {
    const items = []
    if (n.path && has(n.title)) items.push({ title: n.title, path: n.path, icon: n.icon, sec: '' })
    for (const s of n.sections || []) {
      for (const it of s.items) if (has(it.title) || has(s.title)) items.push({ ...it, sec: has(it.title) ? '' : s.title })
    }
    if (items.length) out.push({ key: n.key, title: n.title, icon: n.icon, items, cur: n.key === props.nav.key })
  }
  return out.sort((a, b) => b.cur - a.cur)
})

// 搜索命中的文字高亮：拆成 [{ t, m }] 片段，不拼 HTML
function mark(text) {
  const k = key.value
  if (!k) return [{ t: text, m: false }]
  const out = []
  let i = 0
  const low = text.toLowerCase()
  for (let j = low.indexOf(k); j >= 0; j = low.indexOf(k, i)) {
    if (j > i) out.push({ t: text.slice(i, j), m: false })
    out.push({ t: text.slice(j, j + k.length), m: true })
    i = j + k.length
  }
  if (i < text.length) out.push({ t: text.slice(i), m: false })
  return out
}

function close() { if (props.mobileOpen) emit('update:mobileOpen', false) }
// 打开搜索结果：清空搜索，恢复显示（新的）当前一级菜单
function pick() { q.value = ''; close() }

// 回车打开第一个结果；Esc 先清空搜索
function onSearchKey(e) {
  if (e.key === 'Enter') {
    const first = found.value[0]?.items[0]
    if (first) { e.preventDefault(); router.push(first.path); pick() }
  } else if (e.key === 'Escape') {
    if (q.value) { e.stopPropagation(); q.value = '' } else close()
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    listEl.value?.querySelector('.zq-sn-it')?.focus()
  }
}
function onListKey(e) {
  if (e.key === 'Escape') {
    if (q.value) { e.stopPropagation(); q.value = ''; qEl.value?.focus() } else close()
    return
  }
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  const list = [...listEl.value.querySelectorAll('.zq-sn-it')]
  const i = list.indexOf(document.activeElement)
  if (i < 0) return
  e.preventDefault()
  if (e.key === 'ArrowUp' && i === 0) qEl.value?.focus()
  else (list[i + (e.key === 'ArrowDown' ? 1 : -1)] || list[i]).focus()
}

// 手机上打开时锁住背后页面滚动，并把焦点放到搜索框
watch(() => props.mobileOpen, async (v) => {
  document.body.classList.toggle('zq-lock', v)
  if (v) { await nextTick(); setTimeout(() => qEl.value?.focus({ preventScroll: true }), 250) }
})
onBeforeUnmount(() => document.body.classList.remove('zq-lock'))
</script>
