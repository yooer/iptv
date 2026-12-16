// 模块页面开发工具包（模块构建时把 '@zq/sdk' 指向 /sdk/zq.js）。
// 与基座共用登录状态、接口封装、多语言和通用组件，模块页面风格与基座保持一致。
import { i18n, t } from '../i18n'
import { get as aget, post as apost, put as aput, del as adel } from '../api'

export { api, get, post, put, del, upload, download, ApiError } from '../api'
export { t, te, errText, tm, locale } from '../i18n'
export { toast, toastError } from '../toast'
export { session, hasRole, roleLabel } from '../session'
export { live, netLevel } from '../live'
export { bytes, rate, datetime, duration, durationText, relTime, daysLeft, dateLeft, num, wan, scheduleText } from '../format'
// 统一轮询：页面隐藏时暂停、同一接口共享请求（用法见 docs/ui-guide.md）
export { usePoll, useSubscribe, subscribe, refreshSub, startPoll } from '../poll'
export { loadSize, saveSize } from '../pagesize'
export { default as Icon } from '../components/Icon.vue'
export { default as Modal } from '../components/Modal.vue'
export { default as ConfirmButton } from '../components/ConfirmButton.vue'
export { default as ConfirmSwitch } from '../components/ConfirmSwitch.vue'
export { default as Pager } from '../components/Pager.vue'
export { default as TrafficChart } from '../components/TrafficChart.vue'
export { default as RateChart } from '../components/RateChart.vue'
export { default as TweenText } from '../components/TweenText.vue'
export { default as Donut } from '../components/Donut.vue'
// 页面参数（如终端详情的 ?mac=）
export { useRoute, useRouter } from 'vue-router'
export { default as PortIcon } from '../components/PortIcon.vue'
export { default as ZqForm } from '../components/ZqForm.vue'
export { default as IpInput } from '../components/IpInput.vue'
export { default as MacInput } from '../components/MacInput.vue'
export { default as PageHeader } from '../components/PageHeader.vue'
export { default as StatCard } from '../components/StatCard.vue'
export { default as HoverCard } from '../components/HoverCard.vue'
export { default as StatusDot } from '../components/StatusDot.vue'
export { default as Meter } from '../components/Meter.vue'
export { default as ApexChart } from '../components/ApexChart.vue'
export { default as LinkBadge } from '../components/LinkBadge.vue'
export { default as WanBadge } from '../components/WanBadge.vue'
export { default as TimeRanges } from '../components/TimeRanges.vue'
export { isIPv4, isHostIP, maskBits, isMask, isCIDR, isServer, isMAC, normMAC, sameSubnet, check, isHTTPURL } from '../validate'

// 模块自己的词条放在 m.<模块名> 下：mt('wan.title') 等于 t('m.router.wan.title')
export function moduleT(module) {
  return (key, params) => t(`m.${module}.${key}`, params || {})
}

// 模块接口：/api/m/<模块名>/<路径>
export function moduleApi(module) {
  const base = `/m/${module}`
  return {
    get: (p) => aget(base + p),
    post: (p, b) => apost(base + p, b),
    put: (p, b) => aput(base + p, b),
    del: (p) => adel(base + p),
  }
}

export const sdkVersion = 1
export { i18n }
export { default as DateRange } from '../components/DateRange.vue'
export { default as MaskSelect } from '../components/MaskSelect.vue'
export { default as CopyButton } from '../components/CopyButton.vue'
export { default as QrCode } from '../components/QrCode.vue'
export { default as ZqList } from '../components/ZqList.vue'
export { default as SaveBar } from '../components/SaveBar.vue'
export { useDirty } from '../dirty'
export { default as AddrList } from '../components/AddrList.vue'
export { default as GroupSelect } from '../components/GroupSelect.vue'
// 界面改版第 ③ 步新增：编辑抽屉、页签 / 分段、开关、标签、提示条、键值列表、空状态（用法见 docs/ui-guide.md）
export { default as Drawer } from '../components/Drawer.vue'
export { default as Tabs } from '../components/Tabs.vue'
export { default as Seg } from '../components/Seg.vue'
export { default as Switch } from '../components/Switch.vue'
export { default as Badge } from '../components/Badge.vue'
export { default as Note } from '../components/Note.vue'
export { default as KV } from '../components/KV.vue'
export { default as Empty } from '../components/Empty.vue'
export { parseCSV, toCSV, downloadText } from '../csv'
// 界面修改第 1 批：物理网口（电口 / 光口外形，按速率着色）、网口横排（一行最多 6 个，箭头 / 滑动翻页）、网络拓扑（用法见 docs/ui-guide.md）
export { default as NicPort } from '../components/NicPort.vue'
export { default as NicStrip } from '../components/NicStrip.vue'
export { default as NetTopo } from '../components/NetTopo.vue'
export { linkLevel, speedText } from '../components/linkspeed'
// 界面修改第 3 批公共组件：卡片（图标、折叠）、轻量标签、标签输入、抽屉分节、“更多”菜单（用法见 docs/ui-guide.md）
export { default as Card } from '../components/Card.vue'
export { default as Chip } from '../components/Chip.vue'
export { default as TagInput } from '../components/TagInput.vue'
export { default as DrawerSection } from '../components/DrawerSection.vue'
export { default as MoreMenu } from '../components/MoreMenu.vue'
// 可拖动排序的列表（基座 1.0.6 起，从 IPTV 搬来；用法见 docs/ui-guide.md 第 3 节）
export { default as MoveList } from '../components/MoveList.vue'
export { default as RoomPicker } from '../components/RoomPicker.vue'
