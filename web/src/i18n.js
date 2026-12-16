// 多语言：设备语言在创建管理员时选择（重置管理员后可重选），登录页和管理页面都按它显示。
// 新增语言：在 locales/ 加同结构的词条文件，并加入 LANGS（后端 pkg/lang 同步）。
import { createI18n } from 'vue-i18n'
import zhCN from './locales/zh-CN.json'
import en from './locales/en.json'

// 语言名称用各自语言书写
export const LANGS = { 'zh-CN': '简体中文', en: 'English' }

export const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  fallbackLocale: 'zh-CN',
  messages: { 'zh-CN': zhCN, en },
  missingWarn: false,
  fallbackWarn: false,
})

export const t = (...args) => i18n.global.t(...args)
export const te = (key) => i18n.global.te(key)
export const locale = () => i18n.global.locale.value

export function setLang(l) {
  if (!LANGS[l]) l = 'zh-CN'
  i18n.global.locale.value = l
  document.documentElement.lang = l
  document.title = t('app.name')
}

// 模块清单文字（模块名、说明、菜单名）的翻译，没有译文时显示原文
export const tm = (mod, text) => mod?.i18n?.[locale()]?.[text] ?? text

// 接口错误：按错误码显示当前语言的文字，未知错误码显示后端的中文默认文字
// 模块的错误码 <模块>.<原因> 对应模块词条 m.<模块>.errors.<原因>
export function errText(e) {
  const p = e?.params || {}
  if (e?.code && te('errors.' + e.code)) return t('errors.' + e.code, p)
  const [mod, ...rest] = (e?.code || '').split('.')
  const key = `m.${mod}.errors.${rest.join('_')}`
  if (rest.length && te(key)) return t(key, p)
  return e?.message || String(e)
}
