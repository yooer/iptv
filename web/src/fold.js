// 卡片折叠状态：按 key 记在浏览器里（localStorage，读写失败时只在本次页面里记住）；Card、ZqList 共用
import { ref, watch } from 'vue'

const PREFIX = 'zq.fold.'
function read(key, def) {
  try {
    const v = localStorage.getItem(PREFIX + key)
    return v == null ? def : v === '1'
  } catch { return def }
}
function write(key, v) {
  try { localStorage.setItem(PREFIX + key, v ? '1' : '0') } catch { /* 隐私模式等：不记 */ }
}

// useFold(() => key, 默认是否折叠) → { folded, toggle }；没有 key 时不记
export function useFold(getKey, def = false) {
  const folded = ref(getKey() ? read(getKey(), def) : def)
  watch(getKey, (k) => { if (k) folded.value = read(k, def) })
  function toggle() {
    folded.value = !folded.value
    const k = getKey()
    if (k) write(k, folded.value)
  }
  return { folded, toggle }
}
