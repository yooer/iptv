<template>
  <!-- 顶栏“版本升级”（只给管理员）：有新版本时显示当前 → 新版本、更新说明（发布日期、前 3 条、另有 N 项），可忽略此版本（记在本机浏览器）；
       没有新版本时显示已是最新和检查更新。手机宽度没有新版本时不显示按钮。
       新版本已写入、等待重启切换时（固件 1.0.3）一直亮点，最上面写明计划重启时间，点进版本升级页处理。
       模块版本独立于固件：已装模块有新版本时也亮点，下面列出“模块可以升级”，点进模块管理升级 -->
  <TopPop id="upgrade" icon="up-circle" :label="staged ? $t('upd.staged_label', { v: staged.to }) : hasNew ? $t('shell.upgrade_avail', { v: latest.version }) : mods.length ? $t('upd.mods_avail', { n: mods.length }) : $t('upd.latest_now')" :title="$t('upd.title')"
    :pip="!!staged || hasNew || mods.length > 0" :wide-only="!staged && !hasNew && !mods.length" pop-class="zq-up" @open="load">
    <template v-if="staged">
      <div class="zq-tp-h"><b>{{ $t('upd.staged_title') }}</b><Badge kind="acc">{{ $t('upd.staged_badge') }}</Badge></div>
      <div class="zq-up-ver"><span class="mono">{{ staged.from }}</span><Icon name="chevron-right" :size="14" /><span class="mono new">{{ staged.to }}</span></div>
      <div class="zq-up-nh">{{ staged.reboot_at ? $t('upd.staged_at', { t: shortTime(staged.reboot_at) }) : $t('upd.staged_wait') }}</div>
      <div class="zq-tp-f"><router-link to="/system/upgrade" class="btn sm pri"><Icon name="power" :size="14" />{{ $t('upd.staged_go') }}</router-link></div>
    </template>
    <template v-else-if="hasNew">
      <div class="zq-tp-h"><b>{{ $t('upd.found') }}</b><Badge kind="acc">{{ $t('upd.suggest') }}</Badge></div>
      <div class="zq-up-ver"><span class="mono">{{ st.version }}</span><Icon name="chevron-right" :size="14" /><span class="mono new">{{ latest.version }}</span></div>
      <div class="zq-up-nh">{{ latest.date ? $t('upd.notes_date', { d: mdd(latest.date) }) : $t('upd.notes') }}</div>
      <ul v-if="notes.length" class="zq-up-notes">
        <li v-for="(n, i) in notes.slice(0, 3)" :key="i">{{ n }}</li>
        <li v-if="notes.length > 3" class="faint">{{ $t('upd.more', { n: notes.length - 3 }) }}</li>
      </ul>
      <div v-else class="zq-up-empty faint">{{ $t('upd.no_notes') }}</div>
      <div class="zq-tp-f">
        <button type="button" class="btn sm ghost" @click="ignore">{{ $t('upd.ignore') }}</button>
        <router-link to="/system/upgrade" class="btn sm">{{ $t('upd.view') }}</router-link>
        <!-- 一键升级：到“版本升级”页面直接弹出确认（确认框不放在弹层里：点确认框会关掉弹层） -->
        <router-link :to="{ path: '/system/upgrade', query: { install: 1 } }" class="btn sm pri"><Icon name="upload" :size="14" />{{ $t('upd.upgrade_now') }}</router-link>
      </div>
    </template>
    <template v-else>
      <div class="zq-tp-h"><b>{{ $t('upd.title') }}</b><StatusDot :level="st.check_error ? 'warn' : 'ok'">{{ st.check_error ? $t('upd.check_failed') : $t('upd.latest_now') }}</StatusDot></div>
      <div class="zq-cl-st">
        <span class="zq-cl-ic ok"><Icon name="circle-check" :size="22" /></span>
        <div class="zq-cl-name">
          <b>{{ $t('upd.latest_now') }}</b>
          <small>{{ $t('upd.current', { v: st.version || '-' }) }}<template v-if="st.checked"> · {{ $t('upd.checked', { t: shortTime(st.checked) }) }}</template></small>
          <small v-if="ignoredVer">{{ $t('upd.ignored', { v: ignoredVer }) }} <button type="button" class="btn link zq-up-un" @click="unignore">{{ $t('upd.unignore') }}</button></small>
        </div>
      </div>
      <div class="zq-tp-f">
        <router-link to="/system/upgrade" class="zq-tp-link">{{ $t('upd.manage') }}</router-link>
        <button type="button" class="btn sm" :disabled="checking" @click="check"><Icon name="refresh" :size="14" />{{ checking ? $t('upd.checking') : $t('shell.check_update') }}</button>
      </div>
    </template>
    <template v-if="mods.length">
      <div class="zq-tp-h zq-up-mh"><b>{{ $t('upd.mods_title') }}</b></div>
      <ul class="zq-up-notes">
        <li v-for="m in mods" :key="m.name">{{ m.title || m.name }} <span class="mono">{{ m.installed }} → {{ m.version }}</span><span v-if="m.needs_core" class="faint"> · {{ $t('modules.needs_core', { v: m.needs_core }) }}</span></li>
      </ul>
      <div class="zq-tp-f"><router-link to="/system/modules" class="btn sm">{{ $t('upd.go_modules') }}</router-link></div>
    </template>
  </TopPop>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import TopPop from './TopPop.vue'
import Badge from '../components/Badge.vue'
import Icon from '../components/Icon.vue'
import StatusDot from '../components/StatusDot.vue'
import { get, post } from '../api'
import { t } from '../i18n'
import { toast, toastError } from '../toast'
import { shortTime } from '../alertfmt'

const KEY = 'zq-upgrade-ignore' // 忽略的版本号（本机浏览器）
const st = ref({})
const checking = ref(false)
const ignored = ref(readIgnore())

function readIgnore() { try { return localStorage.getItem(KEY) || '' } catch { return '' } }
function writeIgnore(v) { try { v ? localStorage.setItem(KEY, v) : localStorage.removeItem(KEY) } catch { /* 无痕模式：只在本次有效 */ } ignored.value = v }

async function load() {
  try { st.value = await get('/system/upgrade') } catch { /* 检查失败不提示 */ }
}
// 版本升级页里写完新版本、改时间、取消后发 zq-upgrade 事件，这里跟着刷新（不另外轮询）
onMounted(() => { load(); window.addEventListener('zq-upgrade', load) })
onUnmounted(() => window.removeEventListener('zq-upgrade', load))

const latest = computed(() => st.value.latest || {})
const staged = computed(() => st.value.staged || null)
const mods = computed(() => st.value.modules || [])
const hasNew = computed(() => !!latest.value.version && latest.value.version !== ignored.value)
const ignoredVer = computed(() => (latest.value.version && latest.value.version === ignored.value ? ignored.value : ''))
// 更新说明：每行一条，去掉行首的列表符号
const notes = computed(() => (latest.value.notes || '').split('\n').map((s) => s.replace(/^\s*(?:[-*•·]|\d+[.、)])\s*/, '').trim()).filter(Boolean))
const mdd = (ts) => { const d = new Date(ts * 1000); return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}` }

function ignore() {
  writeIgnore(latest.value.version)
  toast(t('upd.ignored_toast', { v: latest.value.version }))
}
function unignore() { writeIgnore('') }
async function check() {
  checking.value = true
  try {
    st.value = await post('/system/upgrade/check')
    toast(st.value.latest?.version ? t('shell.upgrade_avail', { v: st.value.latest.version }) : t('upd.latest_now'))
  } catch (e) { toastError(e) } finally { checking.value = false }
}
</script>
