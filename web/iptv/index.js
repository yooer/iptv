// IPTV 模块的管理页面入口：页面名对应菜单路径 /m/iptv/<页面名>
import Status from './pages/Status.vue'
import Channels from './pages/Channels.vue'
import Uplinks from './pages/Uplinks.vue'
import Settings from './pages/Settings.vue'
import Epg from './pages/Epg.vue'
import Replay from './pages/Replay.vue'
import zhCN from './locales/zh-CN.json'
import en from './locales/en.json'

export default {
  pages: { status: Status, channels: Channels, uplinks: Uplinks, settings: Settings, epg: Epg, replay: Replay },
  messages: { 'zh-CN': zhCN, en },
}
