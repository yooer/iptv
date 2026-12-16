// 浏览器标签页标题：“设备名称 - 页面名”（绑定了云平台时设备名称是云平台上的名称，没绑定时用产品名），
// 同一台电脑开着几台网关时容易区分是哪台设备、哪个页面。设备名称由顶栏云平台弹层（CloudPop）的授权状态轮询更新。
import { ref } from 'vue'
import { t } from './i18n'

export const siteName = ref('')

// tabTitle 返回标签页标题；page 为空（登录、首次创建管理员等）时只有名称
export function tabTitle(page) {
  const name = siteName.value || t('app.name')
  return page ? `${name} - ${page}` : name
}
