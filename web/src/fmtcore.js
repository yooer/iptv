// 时间、数字的显示格式（纯函数，不依赖 i18n，单元测试直接调用；页面用 format.js 里绑定了当前语言的版本）。
// tr(key, params) 返回已翻译的文字，key 为 fmt.* / duration.* / time.* 词条；zh 为是否中文环境。

const p2 = (n) => String(n).padStart(2, '0')

// 秒或毫秒都认：小于 1e12 的当作秒
export function toMs(ts) {
  if (ts == null || ts === '') return NaN
  if (ts instanceof Date) return ts.getTime()
  const n = typeof ts === 'string' && !/^\d+(\.\d+)?$/.test(ts) ? Date.parse(ts) : Number(ts)
  if (!Number.isFinite(n) || n <= 0) return NaN
  return n < 1e12 ? n * 1000 : n
}

const dayStart = (ms) => { const d = new Date(ms); d.setHours(0, 0, 0, 0); return d.getTime() }
// 两个时间相差的自然日数（按本地日期，夏令时也不会算错）
const dayDiff = (a, b) => Math.round((dayStart(a) - dayStart(b)) / 86400000)
const ymd = (d) => `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}`

// 相对时间：今天 06:00 / 昨天 22:10 / 11-05 14:20 / 跨年 2025-12-01 14:20
export function relTime(ts, tr, now = Date.now()) {
  const ms = toMs(ts)
  if (Number.isNaN(ms)) return '—'
  const d = new Date(ms)
  const hm = `${p2(d.getHours())}:${p2(d.getMinutes())}`
  const diff = dayDiff(now, ms)
  if (diff === 0) return tr('fmt.today', { t: hm })
  if (diff === 1) return tr('fmt.yesterday', { t: hm })
  if (d.getFullYear() === new Date(now).getFullYear()) return `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${hm}`
  return `${ymd(d)} ${hm}`
}

// 剩余天数：还有 418 天 / 今天到期 / 已过期 3 天（按自然日）
export function daysLeft(ts, tr, now = Date.now()) {
  const ms = toMs(ts)
  if (Number.isNaN(ms)) return '—'
  const n = dayDiff(ms, now)
  if (n === 0) return tr('fmt.due_today')
  // 英文区分单复数（day / days）：词条 *_1 为 1 天时的写法
  if (n > 0) return tr(n === 1 ? 'fmt.days_left_1' : 'fmt.days_left', { n })
  return tr(n === -1 ? 'fmt.expired_days_1' : 'fmt.expired_days', { n: -n })
}

// 日期 + 剩余：2027-12-31（还有 418 天）
export function dateLeft(ts, tr, now = Date.now()) {
  const ms = toMs(ts)
  if (Number.isNaN(ms)) return '—'
  return tr('fmt.date_left', { d: ymd(new Date(ms)), left: daysLeft(ms, tr, now) })
}

// 时长：两级单位，后一级为 0 时省略（“8 小时”“1 天”“3 分 20 秒”“45 秒”）
export function durationText(sec, tr) {
  sec = Math.max(0, Math.floor(Number(sec) || 0))
  const d = Math.floor(sec / 86400), h = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60
  if (d) return h ? tr('duration.d', { d, h }) : tr('fmt.d', { d })
  if (h) return m ? tr('duration.h', { h, m }) : tr('fmt.h', { h })
  if (m) return s ? tr('duration.m', { m, s }) : tr('fmt.m', { m })
  return tr('fmt.s', { s })
}

// 千分位：12,345（小数保留原样）
export function num(n) {
  if (n == null || n === '' || !Number.isFinite(Number(n))) return '—'
  const [i, f] = String(Number(n)).split('.')
  return i.replace(/\B(?=(\d{3})+(?!\d))/g, ',') + (f ? '.' + f : '')
}

// 大数：中文“1.28 万 / 3.2 万 / 1.5 亿”，英文“1.28M / 32K”；小于 1 万（英文小于 1000）按千分位
export function wan(n, zh) {
  if (n == null || n === '' || !Number.isFinite(Number(n))) return '—'
  n = Number(n)
  const a = Math.abs(n)
  const fix = (v) => String(+(v.toFixed(v >= 100 ? 0 : v >= 10 ? 1 : 2)))
  if (zh) {
    if (a >= 1e8) return `${fix(n / 1e8)} 亿`
    if (a >= 1e4) return `${fix(n / 1e4)} 万`
    return num(n)
  }
  if (a >= 1e9) return `${fix(n / 1e9)}B`
  if (a >= 1e6) return `${fix(n / 1e6)}M`
  if (a >= 1e3) return `${fix(n / 1e3)}K`
  return num(n)
}

// 生效时间：每天 09:00–18:00 / 每周一、二、三 08:30–17:30 / 一直生效。
// sched 为 { days: [1..7]（1 为周一）, ranges: [{ start, end }] }，空为一直生效
export function scheduleText(sched, tr) {
  if (!sched || !sched.days?.length) return tr('fmt.always')
  const days = [...new Set(sched.days)].sort((a, b) => a - b)
  const ranges = (sched.ranges || []).map((r) => `${r.start}–${r.end}`).join(tr('fmt.sep'))
  const when = days.length === 7 ? tr('fmt.every_day') : tr('fmt.every_week', { d: days.map((x) => tr('fmt.wd' + x)).join(tr('fmt.sep')) })
  return ranges ? `${when} ${ranges}` : when
}
