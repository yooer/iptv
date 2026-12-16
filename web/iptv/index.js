// IPTV 模块的管理页面入口
import Status from './pages/Status.vue'
import Channels from './pages/Channels.vue'
import Uplinks from './pages/Uplinks.vue'
import Settings from './pages/Settings.vue'
import Epg from './pages/Epg.vue'
import CF from './pages/CF.vue'
import Admins from './pages/Admins.vue'
import zhCN from './locales/zh-CN.json'
import en from './locales/en.json'

export default {
  pages: { status: Status, channels: Channels, uplinks: Uplinks, epg: Epg, cf: CF, admins: Admins, settings: Settings },
  messages: { 'zh-CN': zhCN, en },
}
