// 告警 / 通知的显示文字和图标：日志中心、顶栏通知面板、首页告警动态共用。
import { i18n, locale, t, te } from './i18n'

// 接口名显示为 LAN1、WAN1-2、VLAN 20（与效果图一致，VLAN 和编号之间空一格）
export function ifaceText(n) {
  if (!n) return ''
  const v = /^vlan_(\d+)$/.exec(n)
  if (v) return `VLAN ${v[1]}`
  const m = /^(wan|lan)(?:_(\d+))?$/.exec(n)
  const l = /^wan(\d)l(\d+)$/.exec(n)
  if (l) return `WAN${l[1]}-${l[2]}`
  return m ? `${m[1].toUpperCase()}${m[2] || 1}` : n
}

// 告警类型代码带点（如 ddns.failed），vue-i18n 会把点当成层级：直接到词条对象里按原样查
function lit(group, code, params) {
  const msgs = i18n.global.getLocaleMessage(locale())?.logs?.[group] || {}
  if (typeof msgs[code] === 'string') return msgs[code].replace(/\{(\w+)\}/g, (m, k) => (params && k in params ? String(params[k] ?? '') : m))
  const key = `logs.${group}.${code}`
  return te(key) ? t(key, params || {}) : null
}

// 描述：有专门词条的类型按词条组织文字，其他用原文
export function alertDesc(e) {
  // 负载告警恢复正常：level 为 info
  if (e.type?.startsWith('load.') && e.level === 'info') return lit('descs', 'load.recover', { d: e.detail }) ?? e.detail
  // 对时调整时间：detail 为“对时前 → 对时后”，event 为原因（ifup / recover），iface 为线路
  if (e.type === 'time.jump') {
    const [from, to] = String(e.detail || '').split(' → ')
    return (to && lit('descs', 'time.jump.' + e.event, { from, to, line: ifaceText(e.iface) || e.iface || '' })) || e.detail
  }
  const base = e.type?.startsWith('load.disk') ? 'load.disk' : e.type
  if (!base) return e.detail
  return lit('descs', base, { d: e.type?.startsWith('line.') ? ifaceText(e.detail) || e.detail : e.detail }) ?? e.detail
}

// 类型名：load.disk:/data 显示为“磁盘使用率 /data”
export function alertType(e) {
  const base = e.type?.startsWith('load.disk') ? 'load.disk' : e.type
  const s = (base && lit('types', base)) || base
  return e.type?.startsWith('load.disk:') ? `${s} ${e.type.slice(10)}` : s
}

// 类型图标（web/src/icons 里已有的 svg）：按类型前缀匹配，认不出的按级别
const ICONS = [
  ['line.recovered', 'plug-connected'], ['line.up', 'plug-connected'], ['line.', 'plug-connected-x'],
  ['share.', 'router'], ['web.', 'shield-lock'], ['ddns.', 'world'], ['loop', 'refresh'], ['arp.', 'mac'],
  ['load.cpu', 'cpu'], ['load.mem', 'server'], ['load.conns', 'activity'], ['load.disk', 'database'],
  ['upgrade.', 'up-circle'], ['module.', 'package'], ['backup.', 'restore'], ['system.boot', 'power'], ['time.', 'clock'],
  ['sys.', 'alert-triangle'], ['license.', 'license'], ['iptv.', 'tv'], ['remote.', 'lock'], ['health.', 'heart-pulse'],
]
export function alertIcon(e) {
  const hit = ICONS.find(([p]) => e.type?.startsWith(p))
  return hit ? hit[1] : e.level === 'info' ? 'info-circle' : 'alert-triangle'
}

// 颜色：故障红、警告橙、恢复类绿、其他蓝
export function alertTone(e) {
  if (/(\.up|\.recovered|recover)$/.test(e.type || '') || (e.type?.startsWith('load.') && e.level === 'info')) return 'ok'
  return e.level === 'danger' ? 'bad' : e.level === 'warn' ? 'warn' : 'acc'
}

// 时间：今天只显示时分，昨天“昨天 HH:MM”，更早“MM-DD HH:MM”
export function shortTime(ts) {
  if (!ts) return ''
  const d = new Date(ts * 1000), now = new Date()
  const p = (n) => String(n).padStart(2, '0')
  const hm = `${p(d.getHours())}:${p(d.getMinutes())}`
  const day = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const diff = Math.round((day(now) - day(d)) / 86400000)
  if (diff === 0) return hm
  if (diff === 1) return t('ntf.yesterday', { t: hm })
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${hm}`
}
