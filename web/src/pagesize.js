// 列表每页条数：按列表记在浏览器里，默认 10 条
export function loadSize(key, def = 10) {
  try { const v = +localStorage.getItem('zq-size-' + key); return [10, 20, 50, 100].includes(v) ? v : def } catch { return def }
}
export function saveSize(key, n) {
  try { localStorage.setItem('zq-size-' + key, String(n)) } catch { /* 无痕模式 */ }
}
