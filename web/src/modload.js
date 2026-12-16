// 加载模块的页面包 /m-assets/<模块>/index.js（每个模块只加载一次）。
// 模块包导出：{ pages: { <页面名>: 组件 }, widgets: { home: 组件, traffic: 组件, ports: 组件, cards: [{ id, title, comp, w, after, staff }] }, messages: { 'zh-CN': {...}, en: {...} } }
// 下载失败（证书换了、网络中断）时返回 { failed: true, error }：模块页面显示“页面加载失败，请刷新”，不显示成“开发中”；
// 失败的结果不缓存，下次再进页面会重新尝试。
import { i18n } from './i18n'

const cache = new Map()

export function loadModule(name, manifest) {
  if (!cache.has(name)) {
    const url = (f) => new URL(`m-assets/${name}/${f}`, document.baseURI).href
    if (manifest.web?.css && !document.querySelector(`link[data-zq-mod="${name}"]`)) {
      const link = document.createElement('link')
      link.rel = 'stylesheet'
      link.href = url('index.css')
      link.dataset.zqMod = name
      document.head.appendChild(link)
    }
    cache.set(name, import(/* @vite-ignore */ url('index.js')).then((m) => {
      const def = m.default || {}
      for (const [lang, msgs] of Object.entries(def.messages || {})) {
        i18n.global.mergeLocaleMessage(lang, { m: { [name]: msgs } })
      }
      return def
    }).catch((e) => {
      console.warn('模块页面加载失败', name, e)
      cache.delete(name)
      return { failed: true, error: e }
    }))
  }
  return cache.get(name)
}
