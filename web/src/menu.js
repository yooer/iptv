// 菜单：左侧图标栏是一级菜单，页面内第二栏是当前一级菜单下的二级菜单（可分小组，带小标题）。
// 一级菜单的顺序、名称、图标由基座定义（NAVS）；基座页面和各模块 manifest 的菜单项通过 nav 挂到一级菜单下，
// 多个模块可以挂到同一个一级菜单，并用 section 分组（例如“接入管理”下 OLT 一组、TR-069 一组，装了哪个模块显示哪组）。
// 没有任何菜单项的一级菜单不显示；菜单项按角色过滤。字段说明见 docs/module-dev.md“清单 manifest.json”。
import { session } from './session'
import { t, tm } from './i18n'

// 一级菜单（基座定义）：title 是词条键；bottom 的放在图标栏底部。
// 基座 1.0.6 起合并成 11 个左右（负责人 2026-12-13，见决定“左侧菜单合并和应用入口”）：流控并入网络、行为并入安全、无线 AC 并入接入，
// “工具”改名“应用”（全部应用、模块管理和工具页面）。旧清单的 nav 由 MERGED 对到新位置，模块不用改。
export const NAVS = [
  { key: 'overview', title: 'nav.overview', icon: 'dashboard', path: '/dashboard' },
  { key: 'net', title: 'nav.net', icon: 'sitemap' },
  { key: 'mon', title: 'nav.mon', icon: 'device-analytics' },
  { key: 'auth', title: 'nav.auth', icon: 'auth' },
  { key: 'sec', title: 'nav.sec', icon: 'shield-lock' },
  { key: 'iptv', title: 'nav.iptv', icon: 'device-tv' },
  { key: 'access', title: 'nav.access', icon: 'access' },
  { key: 'tel', title: 'nav.tel', icon: 'tel' },
  // 模块自定义的一级菜单插在这里（应用之前），最多 MAX_CUSTOM 个
  { key: 'tools', title: 'nav.apps', icon: 'apps' },
  { key: 'logs', title: 'nav.logs', icon: 'file-text', bottom: true },
  { key: 'sys', title: 'nav.sys', icon: 'settings', bottom: true },
]
const CUSTOM_AT = NAVS.findIndex((n) => n.key === 'tools')

// 合并掉的一级菜单：挂到哪个一级菜单、成为哪个分组（分组名是中文原文，sectionTitle 是词条键）。
// 原来的分组名（如流控的“线路”“终端”）放进菜单项标题前面不合适，统一并成一个分组；排在原有分组后面（order 加 SHIFT）。
const MERGED = {
  qos: { nav: 'net', section: '流控', sectionTitle: 'nav.qos' },
  behav: { nav: 'sec', section: '行为管控', sectionTitle: 'nav.behav' },
  ac: { nav: 'access', section: '无线 AC', sectionTitle: 'nav.ac' },
}
const SHIFT = 1000
// 旧的一级菜单名对到现在的一级菜单（不在菜单里的页面声明的 nav 也要对）
export const navAlias = (key) => MERGED[key]?.nav || key

// 模块自定义的一级菜单最多显示几个（按 nav_order、出现先后）；超出的收进“应用”，每个模块一个分组。
// 第三方插件（插件市场开放后）一律不能自定义一级菜单，只进“应用”。
const MAX_CUSTOM = 2

// 旧清单只写了中文 group 名：对应到一级菜单
const LEGACY = {
  网络设置: 'net', 状态监控: 'mon', 流控分流: 'qos', 认证计费: 'auth', 行为管控: 'behav', 安全设置: 'sec',
  IPTV: 'iptv', 接入管理: 'access', '无线 AC': 'ac', 电话: 'tel', 应用工具: 'tools',
}

// 基座自己的页面：title、sectionTitle 是词条键；section 是分组的中文名（与模块清单里同名的分组合并）
const ADMIN = ['admin']
const STAFF = ['admin', 'engineer']
const BUILTIN = [
  { nav: 'mon', section: '统计', sectionTitle: 'menu.sec_stats', title: 'menu.load', icon: 'bars', path: '/system/load', roles: STAFF, order: 50 },
  // 应用：全部应用（已装模块的入口）、模块管理（从系统搬来，基座 1.0.6）；工具页面在后面的分组
  { nav: 'tools', section: '应用', sectionTitle: 'menu.sec_apps', title: 'menu.apps', icon: 'grid', path: '/apps', order: 1 },
  { nav: 'tools', section: '应用', sectionTitle: 'menu.sec_apps', title: 'menu.modules', icon: 'package', path: '/system/modules', roles: STAFF, order: 2 },
  { nav: 'tools', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.health', icon: 'heart-pulse', path: '/system/health', roles: ADMIN, order: 40 },
  // 日志：“事件”（需要处理的告警、不需要处理的通知）和“日志”（系统、功能、用户）两组
  { nav: 'logs', section: '事件', sectionTitle: 'menu.sec_events', title: 'menu.logs_alert', icon: 'bell', path: '/logs/alert', roles: STAFF, order: 5 },
  { nav: 'logs', section: '事件', sectionTitle: 'menu.sec_events', title: 'menu.logs_notice', icon: 'info-circle', path: '/logs/notice', roles: STAFF, order: 6 },
  { nav: 'logs', section: '日志', sectionTitle: 'menu.sec_logs', title: 'menu.logs_system', icon: 'terminal', path: '/logs/system', roles: STAFF, order: 10 },
  { nav: 'logs', section: '日志', sectionTitle: 'menu.sec_logs', title: 'menu.logs_function', icon: 'timeline', path: '/logs/function', roles: STAFF, order: 20 },
  { nav: 'logs', section: '日志', sectionTitle: 'menu.sec_logs', title: 'menu.logs_user', icon: 'user-clock', path: '/logs/user', roles: ADMIN, order: 30 },
  // 系统：第一项是设置总览（各设置的摘要卡片）
  { nav: 'sys', section: '常规', sectionTitle: 'menu.sec_general', title: 'menu.sys_home', icon: 'grid', path: '/system', roles: ADMIN, order: 5 },
  { nav: 'sys', section: '常规', sectionTitle: 'menu.sec_general', title: 'menu.basic', icon: 'toggle', path: '/system/basic', roles: ADMIN, order: 10 },
  { nav: 'sys', section: '常规', sectionTitle: 'menu.sec_general', title: 'menu.advanced', icon: 'tune', path: '/system/advanced', roles: ADMIN, order: 20 },
  { nav: 'sys', section: '常规', sectionTitle: 'menu.sec_general', title: 'menu.push', icon: 'send', path: '/system/notify', roles: ADMIN, order: 30 },
  { nav: 'sys', section: '安全与账号', sectionTitle: 'menu.sec_account', title: 'menu.license', icon: 'license', path: '/system/license', order: 40 },
  { nav: 'sys', section: '安全与账号', sectionTitle: 'menu.sec_account', title: 'menu.users', icon: 'user-circle', path: '/system/users', roles: ADMIN, order: 50 },
  { nav: 'sys', section: '安全与账号', sectionTitle: 'menu.sec_account', title: 'menu.remote', icon: 'remote', path: '/system/remote', roles: ADMIN, order: 60 },
  { nav: 'sys', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.upgrade', icon: 'up-circle', path: '/system/upgrade', roles: ADMIN, order: 70 },
  { nav: 'sys', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.hardware', icon: 'cpu', path: '/system/hardware', roles: ADMIN, order: 80 },
  { nav: 'sys', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.storage', icon: 'hdd', path: '/system/storage', roles: ADMIN, order: 85 },
  { nav: 'sys', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.power', icon: 'power', path: '/system/power', roles: ADMIN, order: 90 },
  // 开源许可：所有角色都能看（固件里第三方软件的许可证、GPL 源码获取方式）
  { nav: 'sys', section: '维护', sectionTitle: 'menu.sec_maint', title: 'menu.opensource', icon: 'file-text', path: '/system/opensource', order: 110 },
]

const visible = (item) => !item.roles?.length || item.roles.includes(session.user?.role)

// 菜单项挂到哪个一级菜单：nav > 旧的中文 group 名 > group 名本身（模块自定义一级菜单）> 模块名
function navKeyOf(m, it) {
  if (it.nav) return it.nav
  if (it.group && LEGACY[it.group]) return LEGACY[it.group]
  return it.group || m.name
}

// 生成菜单：[{ key, title, icon, path, bottom, sections: [{ key, title, items: [{ title, path, icon, order }] }] }]
export function buildMenu(modules) {
  const navs = new Map(NAVS.map((n, i) => [n.key, { ...n, title: t(n.title), pos: i, entries: [] }]))
  const custom = []
  const add = (key, entry, fallback) => {
    if (!navs.has(key)) {
      const n = { key, title: fallback.title, icon: fallback.icon, order: fallback.order, seq: custom.length, entries: [] }
      navs.set(key, n)
      custom.push(n)
    }
    navs.get(key).entries.push(entry)
  }
  for (const m of modules || []) {
    for (const it of m.menu || []) {
      if (!visible(it) || !it.path) continue
      const key = navKeyOf(m, it)
      const mg = MERGED[key]
      add(mg ? mg.nav : key, {
        title: tm(m, it.title), path: it.path, icon: it.icon || '', order: (it.order || 0) + (mg ? SHIFT : 0),
        section: mg ? mg.section : it.section || '', sectionTitle: mg ? t(mg.sectionTitle) : it.section ? tm(m, it.section) : '', builtin: !!mg, module: m,
      }, { title: tm(m, it.group || m.title), icon: it.group_icon || 'puzzle', order: it.nav_order || 0 })
    }
  }
  for (const b of BUILTIN) {
    if (!visible(b)) continue
    add(b.nav, { title: t(b.title), path: b.path, icon: b.icon, order: b.order, section: b.section || '', sectionTitle: b.sectionTitle ? t(b.sectionTitle) : '', builtin: true })
  }
  // 模块自定义的一级菜单：按 nav_order、出现先后排在“电话”和“应用”之间；超过 MAX_CUSTOM 个的收进“应用”，一级菜单名作分组
  custom.sort((a, b) => a.order - b.order || a.seq - b.seq)
  const shown = custom.slice(0, MAX_CUSTOM)
  for (const n of custom.slice(MAX_CUSTOM)) {
    for (const e of n.entries) navs.get('tools').entries.push({ ...e, section: 'nav:' + n.key, sectionTitle: n.title, builtin: true, order: e.order + SHIFT * (2 + n.seq) })
    navs.delete(n.key)
  }
  shown.forEach((n, i) => { n.pos = CUSTOM_AT - 1 + (i + 1) / (shown.length + 1) })

  const list = []
  for (const n of navs.values()) {
    if (!n.path && !n.entries.length) continue
    list.push({ key: n.key, title: n.title, icon: n.icon, path: n.path || '', bottom: !!n.bottom, pos: n.pos, sections: groupSections(n) })
  }
  return list.sort((a, b) => a.pos - b.pos)
}

// 同名 section 合并（基座的译名优先）；分组按组内最小 order 排序，组内按 order 排序
function groupSections(n) {
  const map = new Map()
  for (const e of n.entries) {
    let s = map.get(e.section)
    if (!s) map.set(e.section, (s = { key: e.section, title: e.sectionTitle, min: e.order, items: [] }))
    if (e.builtin && e.sectionTitle) s.title = e.sectionTitle
    s.min = Math.min(s.min, e.order)
    s.items.push({ title: e.title, path: e.path, icon: e.icon || n.icon, order: e.order, module: e.module?.name || '' })
  }
  const list = [...map.values()].sort((a, b) => a.min - b.min)
  for (const s of list) s.items.sort((a, b) => a.order - b.order)
  return list.map(({ key, title, items }) => ({ key, title, items }))
}

// 一级菜单下的全部菜单项（按显示顺序）
export const itemsOf = (nav) => (nav?.sections || []).flatMap((s) => s.items)

// 点击一级菜单时进入的页面
export function firstPath(nav) {
  return nav.path || itemsOf(nav)[0]?.path || ''
}

// 当前路径所在的位置：{ nav: 一级菜单, item: 菜单项 }
export function locate(menu, path) {
  for (const n of menu) {
    if (n.path && n.path === path) return { nav: n, item: null }
    const item = itemsOf(n).find((it) => it.path === path)
    if (item) return { nav: n, item }
  }
  return { nav: null, item: null }
}

// 不在菜单里的页面（模块清单 pages）：{ title: 翻译后的页面名, nav: 所属一级菜单 }，没有声明时返回 null
export function extraPage(modules, path) {
  for (const m of modules || []) {
    const p = (m.pages || []).find((x) => x.path === path)
    if (p) return { title: tm(m, p.title), nav: p.nav || '' }
  }
  return null
}

// 全部页面（顶栏快速搜索用）：[{ title: '网络 · DHCP 服务', path, icon }]
export function allPages(menu) {
  const out = []
  for (const n of menu) {
    const items = itemsOf(n)
    if (n.path) out.push({ title: n.title, path: n.path, icon: n.icon })
    for (const it of items) out.push({ title: items.length > 1 || n.path ? `${n.title} · ${it.title}` : it.title, path: it.path, icon: it.icon })
  }
  return out
}
