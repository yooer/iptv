// 网口速率的颜色档位和文字（LinkBadge、NicPort 共用）
// 档位：down 未连接 / 100m / 1g / 2g5（2.5G、5G）/ 10g / 25g（25G 及以上，含 40G、100G）/ error 异常；颜色见 styles/widgets.css 的 --link-*
export function linkLevel(link, speed, error) {
  if (error) return 'error'
  if (!link) return 'down'
  const s = speed || 0
  if (s >= 25000) return '25g'
  if (s >= 10000) return '10g'
  if (s >= 2500) return '2g5'
  if (s >= 1000) return '1g'
  return '100m'
}

// 速率文字：100G、40G、25G、10G、5G、2.5G、1000M、100M、10M；short 时 1000M 写成 1G
export function speedText(s, short) {
  if (!s) return ''
  if (s >= 10000) return s / 1000 + 'G'
  if (s >= 2500) return (s % 1000 ? (s / 1000).toFixed(1) : s / 1000) + 'G'
  if (s >= 1000) return short ? s / 1000 + 'G' : '1000M'
  return s + 'M'
}
