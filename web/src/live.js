// 实时状态：顶栏、首页和各模块首页卡片共用，每 5 秒采集一次，按网口计算速率。
// 一个合并接口 /system/live 同时返回系统状态、网口和路由系统的状态总览（没装路由系统时没有），顶栏按总览变色；
// 首页的在线终端数、拓扑里各内网的在线终端数也取自总览（clients_online、clients_by_iface），不再另外拉终端列表。
// 走统一轮询（poll.js）：页面隐藏时暂停，回来时立即采集一次；暂停期间的速率基线作废（不把隐藏期间的平均值当成当前速率）。
import { computed, reactive } from 'vue'
import { get } from './api'
import { startPoll } from './poll'

export const live = reactive({
  status: {},         // /system/status
  ports: [],          // /system/ports，附加 rx/tx（bit/s）
  wan: { rx: 0, tx: 0, count: 0 }, // 所有 WAN 口合计；count 为 WAN 口数量
  summary: null,      // 路由系统的状态总览（GET /m/router/monitor/summary 同样的内容）；没装路由系统或取不到为 null
  updated: 0,         // 最近一次采集成功的时间（毫秒）
  tick: 0,            // 每次采集成功后加一，供页面记录曲线
  rated: false,       // 这次采集的速率是实测的（有上一次的基线）；页面记录曲线时只记实测的点
  measured: false,    // 已经算出过实测速率（之前显示“-”，不显示 0）
})

export const INTERVAL = 5000 // 刷新间隔（毫秒）
const MIN_GAP = 2000 // 两次采集至少隔这么久才算速率（毫秒）

// 外网总体状态：ok 全部线路在线 / warn 有线路断开 / bad 全部断开 / '' 不知道（没装路由系统、没有外网）
export const netLevel = computed(() => {
  const s = live.summary
  if (!s || !s.wan_total) return ''
  if (s.wan_online >= s.wan_total) return 'ok'
  return s.wan_online > 0 ? 'warn' : 'bad'
})

let poller = null
let users = 0
let last = null

async function poll() {
  try {
    const r = await get('/system/live')
    const st = r.status || {}
    const ps = r.ports || []
    const sum = r.router_summary || null
    const now = Date.now()
    // 和上次采集隔得太近（如加载完模块马上补采一次）时，网关的流量计数还没更新，算出来是 0：
    // 这次不算速率、不换基线，速率沿用上次的显示，等下一次正常间隔的采集再算
    const tooSoon = !!last && now - last.t < MIN_GAP
    const dt = last && !tooSoon ? (now - last.t) / 1000 : 0
    // 没有基线（第一次采集、从隐藏回来）：速率先沿用上次的显示，下一次采集再算
    const old = Object.fromEntries((live.ports || []).map((p) => [p.name, p]))
    for (const p of ps) {
      const prev = last?.ports[p.name]
      p.rx = prev && dt > 0 ? Math.max(0, (p.rx_bytes - prev.rx) * 8 / dt) : old[p.name]?.rx || 0
      p.tx = prev && dt > 0 ? Math.max(0, (p.tx_bytes - prev.tx) * 8 / dt) : old[p.name]?.tx || 0
    }
    live.rated = !!last && dt > 0
    if (live.rated) live.measured = true
    if (!tooSoon) last = { t: now, ports: Object.fromEntries(ps.map((p) => [p.name, { rx: p.rx_bytes, tx: p.tx_bytes }])) }
    const wans = ps.filter((p) => p.role === 'wan')
    live.wan = { rx: wans.reduce((s, p) => s + p.rx, 0), tx: wans.reduce((s, p) => s + p.tx, 0), count: wans.length }
    live.status = st
    live.ports = ps
    live.summary = sum
    live.updated = now
    live.tick++
  } catch { /* 401 会自动跳到登录页，其他错误下次重试 */ }
}

export function startLive() {
  if (users++ === 0) poller = startPoll(poll, INTERVAL, { onResume: () => { last = null } })
}

export function stopLive() {
  if (--users === 0) {
    poller?.stop()
    poller = null
    last = null
  }
}

// 模块列表刚取到时（路由系统刚出现）立即重新采集一次，顶栏不用等 5 秒才变色
// （这次不算速率：离上次采集太近，算出来的速率不准）
export function refreshLive() {
  if (users === 0 || !poller) return
  last = null
  poller.refresh()
}
