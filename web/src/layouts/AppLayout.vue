<template>
  <!-- 管理页面框架：左侧图标栏（一级菜单）+ 顶栏（标题、快速搜索、告警、主题、账号）+ 页面内第二栏（二级菜单）；
       手机宽度：图标栏收起，底部栏放常用一级菜单，其余在“更多”面板里，第二栏收进全屏列表 -->
  <div class="zq-shell" :class="{ 'has-sub': hasSub }">
    <aside class="zq-rail">
      <router-link to="/dashboard" class="zq-brand" :aria-label="$t('app.name')"><Icon name="brand-rail" :size="28" /></router-link>
      <nav class="zq-rail-nav" :aria-label="$t('shell.main_menu')" @keydown="railKey">
        <button v-for="n in mainNavs" :key="n.key" type="button" class="zq-rail-it" :class="{ on: n.key === curKey }"
          :aria-label="n.title" :aria-current="n.key === curKey ? 'page' : null"
          @click="openNav(n)" @mouseenter="tipOn($event, n.title)" @mouseleave="tipOff" @focus="tipOn($event, n.title)" @blur="tipOff">
          <Icon :name="n.icon" :size="24" />
        </button>
      </nav>
      <div class="zq-rail-nav zq-rail-foot" @keydown="railKey">
        <button v-for="n in bottomNavs" :key="n.key" type="button" class="zq-rail-it" :class="{ on: n.key === curKey }"
          :aria-label="n.title" :aria-current="n.key === curKey ? 'page' : null"
          @click="openNav(n)" @mouseenter="tipOn($event, n.title)" @mouseleave="tipOff" @focus="tipOn($event, n.title)" @blur="tipOff">
          <Icon :name="n.icon" :size="24" />
        </button>
      </div>
    </aside>

    <!-- 顶栏背景按外网状态变色：全部线路在线绿、有线路断开橙、全部断开红（装了路由系统才有，其他情况为默认底色） -->
    <header class="zq-top" :class="netLevel ? 'net-' + netLevel : ''">
      <button type="button" class="icon-btn zq-menu-btn" :aria-label="$t('shell.more_title')" @click="sheetOpen = true"><Icon name="menu-2" /></button>
      <h1 class="zq-title">
        <template v-if="crumbNav"><span class="grp">{{ crumbNav }}</span><span class="sl">/</span></template>{{ pageTitle }}
      </h1>
      <span class="zq-tagline">{{ $t('app.name') }} · {{ $t('app.short') }}</span>
      <TopStats />
      <div class="grow" />
      <span v-if="netLevel" class="sr-only" role="status">{{ $t('shell.net_' + netLevel) }}</span>
      <QuickSearch :pages="pages" />
      <div class="zq-tb">
        <CloudPop />
        <UpgradePop v-if="hasRole('admin')" />
        <BellPop v-if="hasRole('admin', 'engineer')" />
        <button type="button" class="icon-btn zq-theme-btn" :title="themeLabel" :aria-label="themeLabel" @click="toggleTheme">
          <Icon :name="dark ? 'sun' : 'moon'" />
        </button>
        <div v-if="session.user" ref="userEl" class="zq-user-wrap">
          <button type="button" class="zq-user" :aria-expanded="userOpen" aria-haspopup="menu" @click="userOpen = !userOpen">
            <span class="zq-avatar">{{ avatar }}</span>
            <span class="zq-uname">{{ userName }}</span>
            <Icon name="chevron-down" :size="16" />
          </button>
          <div v-if="userOpen" class="pop zq-user-pop" role="menu">
            <!-- 头部：头像 + 账号 / 角色两行 -->
            <div class="zq-user-h">
              <span class="zq-avatar">{{ avatar }}</span>
              <span class="zq-user-hx"><b class="trunc">{{ userName }}</b><small>{{ roleLabel(session.user.role) }}</small></span>
            </div>
            <div class="pop-sep" />
            <button type="button" class="pop-it" role="menuitem" @click="openPassword"><Icon name="key" :size="16" />{{ $t('top.change_password') }}</button>
            <button type="button" class="pop-it" role="menuitem" @click="openTfa">
              <Icon name="shield-lock" :size="16" /><span class="grow">{{ $t('tfa.title') }}</span>
              <span class="zq-tfa-st" :class="{ on: session.user.two_factor }">{{ session.user.two_factor ? $t('tfa.on_short') : $t('tfa.off_short') }}</span>
            </button>
            <button type="button" class="pop-it" role="menuitem" @click="openLicense"><Icon name="license" :size="16" />{{ $t('top.license_info') }}</button>
            <button type="button" class="pop-it" role="menuitem" @click="toggleTheme(); userOpen = false">
              <Icon :name="dark ? 'sun' : 'moon'" :size="16" />{{ themeLabel }}
            </button>
            <div class="pop-sep" />
            <button type="button" class="pop-it" role="menuitem" @click="logout"><Icon name="logout" :size="16" />{{ $t('top.logout') }}</button>
          </div>
        </div>
      </div>
    </header>

    <SubNav v-if="hasSub" v-model:mobile-open="subOpen" :nav="ctxNav" :menu="menu" :path="route.path" :version="version" :version-title="versionTitle" :can-upgrade="hasRole('admin')" />

    <main class="zq-main">
      <button v-if="hasSub" type="button" class="zq-sn-mbtn" aria-haspopup="true" @click="subOpen = true">
        <Icon name="list" :size="16" /><span class="grow trunc">{{ ctxNav.title }} · {{ pageTitle }}</span><Icon name="chevron-down" :size="16" />
      </button>
      <div class="zq-content">
        <!-- 连续几次请求都连不上网关（网络中断、网关换了证书浏览器拒绝连接）：顶部统一提示，给“刷新”按钮 -->
        <Note v-if="conn.down" kind="bad" class="zq-conn-bar" :title="$t('conn.title')">
          {{ $t('conn.sub') }}
          <template #actions><button type="button" class="btn sm" @click="reloadPage()"><Icon name="refresh" :size="14" />{{ $t('loadfail.refresh') }}</button></template>
        </Note>
        <!-- 要去的页面脚本下载失败：显示“页面加载失败”，刷新后打开那个页面 -->
        <LoadFailed v-if="loadFail" :path="loadFail" />
        <router-view v-else />
      </div>
    </main>

    <!-- 手机底部栏 + “更多”面板 -->
    <nav class="zq-tabbar" :aria-label="$t('shell.main_menu')">
      <button v-for="n in tabNavs" :key="n.key" type="button" :class="{ on: n.key === curKey }" @click="openNav(n)">
        <Icon :name="n.icon" :size="22" /><span>{{ n.title }}</span>
      </button>
      <button type="button" :class="{ on: moreOn }" @click="sheetOpen = true"><Icon name="apps" :size="22" /><span>{{ $t('shell.more') }}</span></button>
    </nav>
    <div class="scrim zq-sheet-scrim" :class="{ show: sheetOpen }" @click="sheetOpen = false" />
    <div class="zq-sheet" :class="{ show: sheetOpen }" role="dialog" :aria-label="$t('shell.more_title')">
      <div class="zq-grab" />
      <div class="zq-sheet-grid">
        <button v-for="n in menu" :key="n.key" type="button" :class="{ on: n.key === curKey }" @click="openNav(n)">
          <Icon :name="n.icon" :size="24" /><span>{{ n.title }}</span>
        </button>
      </div>
    </div>

    <div v-if="tip.text" class="zq-tip right" :style="{ left: tip.x + 'px', top: tip.y + 'px', transform: 'translateY(-50%)' }">{{ tip.text }}</div>
    <ChangePassword :open="pwdOpen" @close="pwdOpen = false" />
    <TwoFactor :open="tfaOpen" @close="tfaOpen = false" />
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch, watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import ChangePassword from '../views/ChangePassword.vue'
import TwoFactor from '../views/TwoFactor.vue'
import SubNav from './SubNav.vue'
import QuickSearch from './QuickSearch.vue'
import TopStats from './TopStats.vue'
import CloudPop from './CloudPop.vue'
import UpgradePop from './UpgradePop.vue'
import BellPop from './BellPop.vue'
import Note from '../components/Note.vue'
import LoadFailed from '../views/LoadFailed.vue'
import { conn, get, post } from '../api'
import { loadFail, reloadPage } from '../loadfail'
import { session, setSession, hasRole, roleLabel } from '../session'
import { t } from '../i18n'
import { tabTitle } from '../sitename'
import { allPages, buildMenu, extraPage, firstPath, itemsOf, locate, navAlias } from '../menu'
import { netLevel, refreshLive, startLive, stopLive } from '../live'
import { startUnread, stopUnread } from '../alerts'
import { dark, toggleTheme } from '../theme'
import { toastError } from '../toast'

const route = useRoute()
const router = useRouter()
const userOpen = ref(false)
const userEl = ref(null)
const pwdOpen = ref(false)
const tfaOpen = ref(false)
const sheetOpen = ref(false)
const subOpen = ref(false)
const version = ref('')
const versionTitle = ref('')

const menu = computed(() => buildMenu(session.modules))
const mainNavs = computed(() => menu.value.filter((n) => !n.bottom))
const bottomNavs = computed(() => menu.value.filter((n) => n.bottom))
const pages = computed(() => allPages(menu.value))
const here = computed(() => locate(menu.value, route.path))

// 不在菜单里的页面（如终端详情）沿用进入前所在的一级菜单，第二栏不消失；直接打开时用模块清单 pages 里声明的一级菜单
const extra = computed(() => (here.value.item || here.value.nav ? null : extraPage(session.modules, route.path)))
const lastKey = ref('')
watch(() => here.value.nav?.key, (k) => { if (k) lastKey.value = k }, { immediate: true })
const ctxNav = computed(() => here.value.nav || menu.value.find((n) => n.key === (lastKey.value || navAlias(extra.value?.nav || ''))) || null)
const curKey = computed(() => ctxNav.value?.key || '')
const hasSub = computed(() => itemsOf(ctxNav.value).length > 1)

const pageTitle = computed(() => here.value.item?.title || extra.value?.title || t(route.meta.title || 'modules.page'))
// 浏览器标签页标题：设备名称 - 页面名（见 sitename.js）
watchEffect(() => { document.title = tabTitle(pageTitle.value) })
onBeforeUnmount(() => { document.title = tabTitle('') })
const crumbNav = computed(() => (ctxNav.value && !ctxNav.value.path ? ctxNav.value.title : ''))

// 手机底部栏：前 4 个一级菜单，其余在“更多”里
const tabNavs = computed(() => mainNavs.value.slice(0, 4))
const moreOn = computed(() => !!curKey.value && !tabNavs.value.some((n) => n.key === curKey.value))

const userName = computed(() => session.user?.display_name || session.user?.username || '')
// 头像：角色名的第一个字（管 / 工 / 前；英文为 A / E / F）
const avatar = computed(() => [...(roleLabel(session.user?.role || '') || userName.value || '?')][0].toUpperCase())
const themeLabel = computed(() => (dark.value ? t('shell.theme_light') : t('shell.theme_dark')))

async function openNav(n) {
  sheetOpen.value = false
  tipOff()
  const p = firstPath(n)
  if (p && p !== route.path) await router.push(p)
}

// 图标栏悬停提示：贴在图标右边
const tip = reactive({ text: '', x: 0, y: 0 })
function tipOn(e, text) {
  const r = e.currentTarget.getBoundingClientRect()
  Object.assign(tip, { text, x: r.right + 10, y: r.top + r.height / 2 })
}
function tipOff() { tip.text = '' }

// 图标栏里用上下方向键移动
function railKey(e) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  const list = [...document.querySelectorAll('.zq-rail-it')]
  const i = list.indexOf(document.activeElement)
  if (i < 0) return
  e.preventDefault()
  ;(list[i + (e.key === 'ArrowDown' ? 1 : -1)] || list[i]).focus()
}

// 换页：关闭面板
watch(() => route.fullPath, () => { sheetOpen.value = false; userOpen.value = false; subOpen.value = false })

// 保存栏等固定在底部的元素按 body 上的类计算左边距（图标栏 + 第二栏）
watchEffect(() => {
  document.body.classList.add('zq-app')
  document.body.classList.toggle('zq-has-sub', hasSub.value)
})

function onDocClick(e) {
  if (userEl.value && !userEl.value.contains(e.target)) userOpen.value = false
}
function onKey(e) {
  if (e.key !== 'Escape') return
  if (sheetOpen.value) sheetOpen.value = false
  else if (userOpen.value) userOpen.value = false
}

onMounted(async () => {
  document.addEventListener('click', onDocClick)
  document.addEventListener('keydown', onKey)
  startLive()
  if (hasRole('admin', 'engineer')) startUnread()
  try {
    session.modules = await get('/modules')
    session.modulesLoaded = true
    refreshLive()
    const si = await get('/system/info')
    session.mode = si.mode || 'gateway'
    version.value = si.version
    // 第二栏底部版本号悬停：提交号和构建时间
    versionTitle.value = [si.commit && t('shell.commit', { v: si.commit }), si.build_time && t('shell.built', { v: si.build_time.replace('T', ' ').replace(/Z$/, ' UTC') })].filter(Boolean).join('\n')
  } catch (e) { toastError(e) }
})
onBeforeUnmount(() => {
  document.removeEventListener('click', onDocClick)
  document.removeEventListener('keydown', onKey)
  document.body.classList.remove('zq-app', 'zq-has-sub')
  stopLive()
  stopUnread()
})

function openPassword() { userOpen.value = false; pwdOpen.value = true }
function openTfa() { userOpen.value = false; tfaOpen.value = true }
function openLicense() { userOpen.value = false; router.push('/system/license') }
async function logout() {
  userOpen.value = false
  try { await post('/auth/logout') } catch { /* 会话可能已失效 */ }
  setSession(null)
  router.push('/login')
}
</script>
