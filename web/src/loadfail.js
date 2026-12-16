// 页面加载失败：页面脚本（基座的懒加载页面、模块页面包）下载失败时显示明确的错误和“刷新”按钮，
// 不再误显示成“开发中”。常见原因是网关换了 HTTPS 证书（浏览器不再信任，脚本请求被拒绝）或网络中断。
import { ref } from 'vue'

// 加载失败的页面地址（路由 fullPath）；为空表示没有
export const loadFail = ref('')

// isLoadError 判断是不是脚本 / 样式下载失败（各浏览器的报错不同）
export function isLoadError(e) {
  const m = String(e?.message || e || '')
  return /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS|Loading (CSS )?chunk .* failed|Failed to load module script/i.test(m) ||
    e?.name === 'ChunkLoadError' || e?.name === 'TypeError' && /fetch|import/i.test(m)
}

// reloadPage 刷新页面（path 不为空时刷新后打开该页面）
export function reloadPage(path) {
  if (path) history.replaceState(history.state, '', '#' + path)
  location.reload()
}
