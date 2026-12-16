// 未读告警数（顶栏铃铛、日志中心、首页告警动态共用）：登录后每 30 秒刷新一次（统一轮询，页面隐藏时暂停）。
// 首页告警动态不再自己轮询告警列表：未读数或级别变了（alertSeq 加一）时再取列表。
import { ref } from 'vue'
import { get } from './api'
import { startPoll } from './poll'

export const unreadAlerts = ref(0)
export const unreadLevel = ref('')
export const alertSeq = ref(0) // 未读数或级别每变一次加一

export async function refreshUnread() {
  try {
    const r = await get('/logs/alert/unread')
    if (r.count !== unreadAlerts.value || r.level !== unreadLevel.value) alertSeq.value++
    unreadAlerts.value = r.count
    unreadLevel.value = r.level
  } catch {
    // 会话失效等：保持原值
  }
}

let poller = null
export function startUnread() {
  if (poller) return
  poller = startPoll(refreshUnread, 30000)
}
export function stopUnread() {
  poller?.stop()
  poller = null
}
