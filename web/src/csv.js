// CSV：列表导入 / 导出用。
// parseCSV：每行一条，逗号（含中文逗号）或 Tab 分隔，支持双引号括起的字段（字段里的 "" 表示一个引号）；空行跳过。
// toCSV：二维数组 → CSV 文字（需要时加引号），前面带 BOM，Excel 打开不乱码。
export function parseCSV(text) {
  const out = []
  for (const raw of String(text || '').replace(/^﻿/, '').split(/\r?\n/)) {
    if (!raw.trim()) continue
    const tab = raw.includes('\t')
    const cells = []
    let cur = '', quoted = false, i = 0
    while (i < raw.length) {
      const ch = raw[i]
      if (quoted) {
        if (ch === '"' && raw[i + 1] === '"') { cur += '"'; i += 2; continue }
        if (ch === '"') { quoted = false; i++; continue }
        cur += ch
      } else if (ch === '"' && !cur.trim()) {
        quoted = true
        cur = ''
      } else if (tab ? ch === '\t' : ch === ',' || ch === '，') {
        cells.push(cur.trim())
        cur = ''
      } else cur += ch
      i++
    }
    cells.push(cur.trim())
    out.push(cells)
  }
  return out
}

const quote = (v) => (/[",\n\r]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v)
export function toCSV(rows) {
  return '﻿' + rows.map((r) => r.map((v) => quote(String(v ?? ''))).join(',')).join('\r\n')
}

// 在浏览器里下载一段文字
export function downloadText(name, text, type = 'text/plain') {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([text], { type: type + ';charset=utf-8' }))
  a.download = name
  document.body.appendChild(a)
  a.click()
  setTimeout(() => { URL.revokeObjectURL(a.href); a.remove() }, 500)
}
