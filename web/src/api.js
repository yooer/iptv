// 接口请求封装：自动带 CSRF 令牌，401 时回到登录页。
// 连接状态：连续 3 次请求连不上网关（网络中断，或网关换了 HTTPS 证书、浏览器拒绝连接）时 conn.down 为 true，
// 管理页面顶部显示统一的提示条（AppLayout）；任何一次请求有响应就恢复。
import { reactive } from 'vue'
import { session } from './session'
import { t } from './i18n'

export const conn = reactive({ fails: 0, down: false })
const DOWN_AFTER = 3
function netFail() {
  conn.fails++
  if (conn.fails >= DOWN_AFTER) conn.down = true
}
function netOk() {
  if (conn.fails || conn.down) Object.assign(conn, { fails: 0, down: false })
}

// code 为后端错误码，页面用 errText() 按当前语言显示
export class ApiError extends Error {
  constructor(status, message, code = '', params = null) {
    super(message)
    this.status = status
    this.code = code
    this.params = params
  }
}

let onUnauthorized = () => {}
export function setUnauthorizedHandler(fn) { onUnauthorized = fn }
// 后端要求先开启两步验证（403 auth.otp_enroll）时调用
let onEnroll = () => {}
export function setEnrollHandler(fn) { onEnroll = fn }

export async function api(method, path, body) {
  const headers = {}
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && session.csrf) headers['X-CSRF-Token'] = session.csrf
  let res
  try {
    res = await fetch('/api' + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
    })
  } catch {
    netFail()
    throw new ApiError(0, t('errors.common.network'), 'common.network')
  }
  netOk()
  let data = null
  try { data = await res.json() } catch { /* 非 JSON 响应 */ }
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/auth/')) onUnauthorized()
    if (res.status === 403 && data?.code === 'auth.otp_enroll') onEnroll()
    throw new ApiError(res.status, data?.error || t('errors.common.http', { status: res.status }), data?.code || 'common.http', data?.params || { status: res.status })
  }
  return data
}

export const get = (p) => api('GET', p)
export const post = (p, b) => api('POST', p, b ?? {})
export const put = (p, b) => api('PUT', p, b ?? {})
export const del = (p) => api('DELETE', p)

// upload 上传文件（multipart），返回 JSON 结果。
export async function upload(path, form) {
  let res
  try {
    res = await fetch('/api' + path, { method: 'POST', headers: { 'X-CSRF-Token': session.csrf || '' }, body: form, credentials: 'same-origin' })
  } catch {
    netFail()
    throw new ApiError(0, t('errors.common.network'), 'common.network')
  }
  netOk()
  let data = null
  try { data = await res.json() } catch { /* 非 JSON 响应 */ }
  if (!res.ok) {
    if (res.status === 401) onUnauthorized()
    throw new ApiError(res.status, data?.error || t('errors.common.http', { status: res.status }), data?.code || 'common.http', data?.params || { status: res.status })
  }
  return data
}

// download 用 POST 请求下载文件（如带密码的备份），保存为响应头里的文件名。
export async function download(path, body) {
  let res
  try {
    res = await fetch('/api' + path, {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': session.csrf || '' },
      body: JSON.stringify(body ?? {}),
    })
  } catch {
    netFail()
    throw new ApiError(0, t('errors.common.network'), 'common.network')
  }
  netOk()
  if (!res.ok) {
    let data = null
    try { data = await res.json() } catch { /* 非 JSON 响应 */ }
    if (res.status === 401) onUnauthorized()
    throw new ApiError(res.status, data?.error || t('errors.common.http', { status: res.status }), data?.code || 'common.http', data?.params || {})
  }
  const name = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition') || '')?.[1] || 'download'
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
