// 浅色 / 深色主题：默认跟随系统；手动切换后写入 <html data-theme> 并记在本机浏览器（zq-theme）。
import { ref } from 'vue'

const KEY = 'zq-theme'
const media = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null

// 当前是否深色（手动选择优先，其次跟随系统）
export const dark = ref(false)

function sync() {
  const t = document.documentElement.dataset.theme
  dark.value = t ? t === 'dark' : !!media?.matches
}

// 启动时恢复手动选择（main.js 在挂载前调用，避免先闪一下浅色）
export function initTheme() {
  try {
    const t = localStorage.getItem(KEY)
    if (t === 'dark' || t === 'light') document.documentElement.dataset.theme = t
  } catch { /* 无痕模式等读不到本地存储：跟随系统 */ }
  media?.addEventListener?.('change', sync)
  sync()
}

export function toggleTheme() {
  const t = dark.value ? 'light' : 'dark'
  document.documentElement.dataset.theme = t
  try { localStorage.setItem(KEY, t) } catch { /* 存不下就只对本次生效 */ }
  sync()
}
