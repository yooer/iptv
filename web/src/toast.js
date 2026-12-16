import { reactive } from 'vue'
import { errText } from './i18n'

export const toasts = reactive([])
let seq = 0

// 成功、提示类消息 2.5 秒后自动消失；错误一直显示，直到点“×”关闭（同样的错误不重复堆叠）
export function toast(message, type = 'success') {
  if (type === 'danger' && toasts.some((t) => t.type === 'danger' && t.message === message)) return
  const id = ++seq
  toasts.push({ id, message, type })
  if (type !== 'danger') setTimeout(() => closeToast(id), 2500)
}
export function closeToast(id) {
  const i = toasts.findIndex((t) => t.id === id)
  if (i >= 0) toasts.splice(i, 1)
}
export const toastError = (e) => toast(errText(e), 'danger')
