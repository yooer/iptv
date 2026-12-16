// 统一轮询：页面隐藏（切到别的标签页、锁屏）时全部暂停，回来时立即各拉一次再按周期继续；
// 一次没结束不会开始下一次（防重入）；在组件里用时卸载自动停止。
//
// 两种用法：
//   1. 共享订阅（同一个接口多处在用时只发一个请求）：
//        const { data, error, refresh } = useSubscribe('/m/router/monitor/ports', 10000)
//      或不在组件里：const off = subscribe(url, ms, (data, err) => …)，不用时 off()。
//      同一 URL 的所有订阅者共用一个定时器，周期取最短的那个；正在请求时新订阅者等同一个结果；
//      刚取到的数据（未过期）直接交给新订阅者，不再请求。url 可以是返回地址的函数（地址变了自动换订阅，返回空则暂停）。
//   2. 页面自己的刷新函数（一次取几个接口、要处理数据时）：
//        const poller = usePoll(load, 10000)            // 挂载时先执行一次
//        const poller = usePoll(load, () => range.value === '1h' ? 10000 : 60000)  // 周期可以随条件变
//      返回 { refresh, pause, resume }；不在组件里用 startPoll(fn, ms)，返回同样的对象外加 stop()。
import { getCurrentInstance, isRef, onBeforeUnmount, onMounted, ref, shallowRef, unref, watch } from 'vue'
import { get } from './api'

const isHidden = () => typeof document !== 'undefined' && document.visibilityState === 'hidden'
const tasks = new Set()

// 一个定时任务：setTimeout 链（上一次结束后才排下一次，按开始时间对齐周期）
class Task {
  constructor(fn, ms, opts = {}) {
    this.fn = fn
    this.ms = ms
    this.timer = 0
    this.busy = false
    this.again = false
    this.stopped = false
    this.paused = false
    this.idle = false // 还没开始（组件挂载前）
    this.started = 0
    this.onResume = opts.onResume
  }
  schedule() {
    clearTimeout(this.timer)
    this.timer = 0
    if (this.stopped || this.paused || this.idle || isHidden() || !(this.ms > 0)) return
    const wait = Math.max(0, this.ms - (Date.now() - this.started))
    this.timer = setTimeout(() => this.tick(), wait)
  }
  async tick() {
    clearTimeout(this.timer)
    this.timer = 0
    if (this.stopped) return
    if (this.busy) { this.again = true; return }
    this.busy = true
    this.started = Date.now()
    try { await this.fn() } catch { /* 页面自己处理错误；这里只保证下次照常 */ } finally { this.busy = false }
    if (this.again && !this.stopped && !isHidden()) { this.again = false; this.tick(); return }
    this.again = false
    this.schedule()
  }
  setMs(ms) {
    if (ms === this.ms) return
    this.ms = ms
    if (!this.busy) this.schedule()
  }
  stop() {
    this.stopped = true
    clearTimeout(this.timer)
    tasks.delete(this)
  }
}

// 页面可见性：隐藏时停掉所有定时器；回来时每个任务立即执行一次
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (isHidden()) {
      for (const k of tasks) { clearTimeout(k.timer); k.timer = 0 }
      return
    }
    for (const k of tasks) {
      if (k.paused || k.idle) continue
      k.onResume?.()
      k.tick()
    }
  })
}

// 不在组件里的轮询（如顶栏实时状态）：马上执行一次（在当前同步代码之后；immediate: false 则等一个周期）
export function startPoll(fn, ms, opts = {}) {
  const k = new Task(fn, ms, opts)
  tasks.add(k)
  const start = (now) => {
    k.idle = false
    if (now) k.tick()
    else { k.started = Date.now(); k.schedule() }
  }
  if (opts.manual) k.idle = true
  else if (opts.immediate === false) start(false)
  else queueMicrotask(() => { if (!k.stopped) start(true) })
  return {
    start: () => start(opts.immediate !== false),
    refresh: () => k.tick(),
    pause: () => { k.paused = true; clearTimeout(k.timer) },
    resume: () => { if (k.paused) { k.paused = false; k.tick() } },
    setPeriod: (v) => k.setMs(v),
    stop: () => k.stop(),
  }
}

// 组件里的轮询：挂载后开始（第一次在 onMounted 里执行，和原来 onMounted(load) 的时机一样），卸载时自动停止；
// ms 可以是数字、ref 或函数（变化时按新周期）
export function usePoll(fn, ms, opts = {}) {
  const read = () => (typeof ms === 'function' ? ms() : unref(ms))
  const inst = getCurrentInstance()
  const h = startPoll(fn, read(), { ...opts, manual: !!inst })
  if (typeof ms === 'function' || isRef(ms)) watch(read, (v) => h.setPeriod(v))
  if (inst) {
    onMounted(h.start)
    onBeforeUnmount(h.stop)
  }
  return h
}

// ---------- 共享订阅：同一个 URL 一个定时器、一个请求 ----------
const subs = new Map() // url → { list: Set<{ ms, cb }>, task, data, err, at, has }

function deliver(e) {
  for (const s of [...e.list]) {
    try { s.cb(e.data, e.err) } catch (x) { console.error(x) }
  }
}
function minMs(e) {
  let m = Infinity
  for (const s of e.list) m = Math.min(m, s.ms || Infinity)
  return m === Infinity ? 0 : m
}

export function subscribe(url, ms, cb) {
  let e = subs.get(url)
  const me = { ms, cb }
  if (!e) {
    e = { list: new Set(), task: null, data: undefined, err: null, at: 0, has: false }
    subs.set(url, e)
    e.list.add(me)
    const k = new Task(async () => {
      try {
        e.data = await get(url)
        e.err = null
        e.has = true
      } catch (err) { e.err = err }
      e.at = Date.now()
      deliver(e)
    }, minMs(e))
    e.task = k
    tasks.add(k)
    k.tick()
  } else {
    e.list.add(me)
    e.task.setMs(minMs(e))
    // 数据还新鲜：直接给新订阅者；正在请求：等结果一起给；否则立即取一次
    if (e.has && Date.now() - e.at < (ms || Infinity)) queueMicrotask(() => { if (e.list.has(me)) cb(e.data, e.err) })
    else if (!e.task.busy) e.task.tick()
  }
  return () => {
    e.list.delete(me)
    if (e.list.size) { e.task.setMs(minMs(e)); return }
    e.task.stop()
    if (subs.get(url) === e) subs.delete(url)
  }
}

// 立即重新取一次（保存后刷新等），所有订阅者都会收到
export function refreshSub(url) {
  const e = subs.get(url)
  if (e) e.task.tick()
}

// 组件里的共享订阅：返回 { data, error, loaded, refresh }；url 可以是函数（返回空时不订阅）
export function useSubscribe(url, ms, onData) {
  const data = shallowRef(undefined)
  const error = shallowRef(null)
  const loaded = ref(false)
  let off = null
  let cur = ''
  const read = () => (typeof url === 'function' ? url() : unref(url))
  const readMs = () => (typeof ms === 'function' ? ms() : unref(ms))
  function bind(u) {
    off?.()
    off = null
    cur = u || ''
    if (!u) return
    off = subscribe(u, readMs(), (d, err) => {
      if (!err) data.value = d
      error.value = err || null
      loaded.value = true
      onData?.(d, err)
    })
  }
  bind(read())
  if (typeof url === 'function' || isRef(url)) watch(read, (u) => { if (u !== cur) bind(u) })
  if (typeof ms === 'function' || isRef(ms)) watch(readMs, () => bind(cur))
  if (getCurrentInstance()) onBeforeUnmount(() => { off?.(); off = null })
  return { data, error, loaded, refresh: () => cur && refreshSub(cur), stop: () => { off?.(); off = null } }
}
