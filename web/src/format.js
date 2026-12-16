import { locale, t } from './i18n'
import * as core from './fmtcore'

// 时长：两级单位，后一级为 0 时省略（“8 小时”“1 天”）；duration 为旧名字
export const durationText = (sec) => core.durationText(sec, t)
export const duration = durationText
// 相对时间“今天 06:00 / 昨天 22:10 / 11-05 14:20 / 2025-12-01 14:20”（秒、毫秒都认）
export const relTime = (ts) => core.relTime(ts, t)
// 剩余天数“还有 418 天 / 今天到期 / 已过期 3 天”
export const daysLeft = (ts) => core.daysLeft(ts, t)
// 日期 + 剩余“2027-12-31（还有 418 天）”
export const dateLeft = (ts) => core.dateLeft(ts, t)
// 千分位 12,345
export const num = core.num
// 大数：中文“1.28 万”，英文“1.28M / 32K”
export const wan = (n) => core.wan(n, locale() === 'zh-CN')
// 生效时间“每天 09:00–18:00 / 每周一、二、三 08:30–17:30 / 一直生效”
export const scheduleText = (sched) => core.scheduleText(sched, t)

export function bytes(n) {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++ }
  return `${n.toFixed(i ? 1 : 0)} ${u[i]}`
}

// bit/s，网络速率按 1000 进制
export function rate(bps) {
  if (!bps || bps < 0) return '0 bps'
  const u = ['bps', 'Kbps', 'Mbps', 'Gbps']
  let i = 0
  while (bps >= 1000 && i < u.length - 1) { bps /= 1000; i++ }
  return `${bps.toFixed(i ? 1 : 0)} ${u[i]}`
}

export function datetime(ts) {
  if (!ts) return '-'
  const d = new Date(ts * 1000)
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
