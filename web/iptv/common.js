// IPTV 页面共用的显示函数
import { ref } from 'vue'
import { moduleT, errText } from '@zq/sdk'

const mt = moduleT('iptv')

// 运行状态 → 文字和状态点颜色（StatusDot 的 level）
const stateLevels = {
  running: 'ok', starting: 'info', reconnecting: 'warn', failed: 'fault', stopped: 'off', disabled: 'off', unlicensed: 'fault', direct: 'info',
}
// 刚启动、还没查到授权（授权条 LicenseBar 收到授权状态时更新）：频道的“未授权”显示成“检查授权中”
export const licChecking = ref(false)
const checking = (s) => s === 'unlicensed' && licChecking.value
// 待机：已开启的按需频道没人看、没在拉流（有人看时自动启动，不是故障）
export const isStandby = (c) => !!c && c.enabled && c.run === 'ondemand' && c.state === 'stopped'
// stateText 返回状态文字；传入频道时，按需频道空闲显示“待机”，故障显示下次自动重试的时间
export const stateText = (s, c) => {
  if (isStandby(c)) return mt('state.standby')
  if (checking(s)) return mt('state.checking')
  if (s === 'failed' && c && c.retry_at) {
    const d = new Date(c.retry_at * 1000)
    const time = String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0')
    return mt('state.failed_retry', { time })
  }
  return mt('state.' + s)
}
export const stateLevel = (s, c) => (isStandby(c) || checking(s) ? 'info' : stateLevels[s] || 'off')
// 状态的鼠标提示（待机说明会自动启动）
export const stateTip = (c) => (isStandby(c) ? mt('state.standby_hint') : '')
// 正在拉流（运行、连接中、重连中）
export const isRunning = (c) => ['running', 'starting', 'reconnecting'].includes(c.state)
// 异常：重连中、故障，或画面黑屏 / 定格
export const isAbnormal = (c) => ['reconnecting', 'failed'].includes(c.state) || badPicture(c)
// 画面判断只对正在拉流的频道有意义：停了、待机、故障的频道，缩略图和画面判断是停之前的旧结果
export const pictureOf = (c) => (isRunning(c) ? c.picture || '' : '')
export const badPicture = (c) => !!pictureOf(c) && pictureOf(c) !== 'ok'

// 当前源：主源 / 备用源 N
export const sourceText = (i) => (i ? mt('ch.backup_n', { n: i }) : mt('ch.main'))

// 频道的最近错误
export const chError = (c) => (c.error ? errText(c.error) : '')

// 播放地址（用管理页面所在的地址 + 输出端口）
export function playUrls(id, port) {
  const host = `${location.protocol === 'https:' ? 'http:' : location.protocol}//${location.hostname}:${port}`
  return { ts: `${host}/live/${id}.ts`, hls: `${host}/hls/${id}/index.m3u8` }
}

// 绑定线路的显示：wan:wan_2 → WAN2，if:eth3.85 → eth3.85，空 → 自动
export function bindText(b, wans = []) {
  if (!b) return mt('ch.bind_auto')
  if (b.startsWith('wan:')) return wans.find((w) => w.name === b.slice(4))?.label || b.slice(4)
  if (b.startsWith('if:')) return b.slice(3)
  return b
}

// 分组下拉里“新建分组…”的取值；保存前用 ensureGroup 先建好分组
export const NEW_GROUP = '\u0000new'
export async function ensureGroup(api, name, groups) {
  if (name && !groups.includes(name)) await api.post('/groups', { name })
}

// macBad 判断格式正确但不能用作接口地址的 MAC：组播（第一字节最低位为 1）或全 0
export const macBad = (m) => {
  const h = String(m || '').toLowerCase().replace(/[^0-9a-f]/g, '')
  return h.length === 12 && ((parseInt(h.slice(0, 2), 16) & 1) === 1 || /^0+$/.test(h))
}
