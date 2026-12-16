// 当前登录状态（全局响应式）。
import { reactive } from 'vue'

export const session = reactive({
  loaded: false,
  initialized: true,
  setupAllowed: false,
  user: null,
  csrf: '',
  modules: [],
  modulesLoaded: false, // 已装模块列表取到过（之前页面显示“…”，不显示“无”）
  lang: 'zh-CN', // 设备语言
  languages: [], // 创建管理员时可选的语言
  enroll2fa: false, // 系统要求管理员开启两步验证而当前账号还没有开启：只能先去设置页
  mode: '', // 工作模式（/system/info 的 mode）：gateway 全能网关、iptv IPTV 服务器；还没取到为空（按全能网关显示）
})

// IPTV 服务器模式（决定 2026-12-09）：页面隐藏 DHCP、终端、流量等和网关有关的内容
export const isIPTVServer = () => session.mode === 'iptv'

import { t } from './i18n'

export const ROLES = ['admin', 'engineer', 'frontdesk']
export const roleLabel = (r) => (ROLES.includes(r) ? t('roles.' + r) : r)

export function setSession(sv) {
  session.user = sv?.user ?? null
  session.csrf = sv?.csrf ?? ''
  session.enroll2fa = !!sv?.enroll_2fa
}

export function hasRole(...roles) {
  return !!session.user && roles.includes(session.user.role)
}
