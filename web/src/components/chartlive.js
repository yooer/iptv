// 实时曲线平滑滚动（ApexChart.vue 使用）：时间轴按采样间隔向左滑动的图（实时吞吐、网口 / 终端速率、线路小图、测速等），
// 新数据到来时不直接“跳”一格，而是先把新画好的曲线整体向右挪一格，再在一个采样间隔内匀速移回原位——看起来时间轴在连续滚动，
// 新点从右边缘慢慢长出来。
//
// 为什么不用 ApexCharts 自带的 dynamicAnimation：它把每个点从旧值竖直变形到新值（同一位置的点上下抖动），不是向左平移；
// 而且每次都要逐帧重算整条路径（实测 CPU 比这里高，见 docs/ui-guide.md“实时曲线”）。这里每次数据到来只重画一次（关闭 ApexCharts 动画），
// 动画只改曲线组和横轴刻度组这几个元素的 translate（不用继承的 CSS 变量：改容器上的变量会让整张图的所有元素重算样式，实测样式计算多一倍）；
// 帧率按移动速度节流（每帧至少移动约 0.5px，最多 30 帧/秒），一格 17px、5 秒的曲线大约 7 帧/秒，亚像素抗锯齿下看不出台阶。
//
// 判断“实时滚动”：两次更新的时间窗（xaxis min/max；没有指定时用数据的首尾时间）一样宽、整体右移了一段（不超过窗宽的 1/4）。
// 不滚动的情况：系统设置了“减少动态效果”、页面隐藏、图表不在可视区域、两次更新相隔超过 3 个采样间隔（页面切回来、轮询暂停后）——直接跳到最新，
// 不积压一串动画；上一段还没走完又来了新数据时接着走，积压超过 2.5 格就丢掉多余的。
const reduce = typeof matchMedia === 'function' ? matchMedia('(prefers-reduced-motion: reduce)') : null
const MIN_STEP_PX = 0.5
const MAX_FPS = 30

// 数据系列的时间范围（只看 [[x, y], …] 形式的数据）
function extent(series) {
  let lo = Infinity, hi = -Infinity
  for (const s of series || []) {
    const d = s?.data
    if (!Array.isArray(d) || !d.length || !Array.isArray(d[0])) continue
    lo = Math.min(lo, d[0][0])
    hi = Math.max(hi, d[d.length - 1][0])
  }
  return lo < hi ? [lo, hi] : null
}

export function createLive() {
  let prev = null // 上一次的 { win: [min, max], fixed: 是否 xaxis 指定, series }
  let lastAt = 0 // 上一次更新的时间
  let anim = null // { from, start, dur }
  let raf = 0
  let shown = '' // 已写到 CSS 变量的值
  let visible = true
  let io = null
  let isLive = false
  let targets = [] // 要平移的元素：曲线组、横轴刻度组（每次重画后重新取）

  const offsetAt = (now) => (anim ? anim.from * Math.max(0, 1 - (now - anim.start) / anim.dur) : 0)
  function apply(v) { for (const e of targets) e.style.translate = v === '0px' ? '' : v + ' 0' }
  function write(px) {
    const v = px > 0.05 ? px.toFixed(2) + 'px' : '0px'
    if (v === shown) return
    shown = v
    apply(v)
  }
  function stop() { cancelAnimationFrame(raf); raf = 0; anim = null; write(0) }
  function loop() {
    raf = 0
    if (!anim) return
    const now = performance.now()
    const off = offsetAt(now)
    // 节流：离上次写入不到一帧间隔（按速度算）就等下一帧
    const speed = anim.from / anim.dur // px/ms
    const gap = Math.max(1000 / MAX_FPS, speed > 0 ? MIN_STEP_PX / speed : 1000)
    if (off <= 0) { stop(); return }
    if (now - (anim.wrote || 0) >= gap) { write(off); anim.wrote = now }
    raf = requestAnimationFrame(loop)
  }

  return {
    get live() { return isLive },
    // 图表元素挂载后：只在可视区域里做动画（离开可视区域时直接停在最新）
    observe(el) {
      if (typeof IntersectionObserver !== 'function' || !el) return
      io = new IntersectionObserver((ents) => { visible = ents.some((e) => e.isIntersecting); if (!visible) stop() })
      io.observe(el)
    },
    dispose() { cancelAnimationFrame(raf); raf = 0; io?.disconnect(); io = null },
    // 准备一次更新：判断是否实时滚动；是的话返回要补的配置（xaxis 范围、关闭 ApexCharts 动画）和补了左侧旧点的数据，并开始滑动。
    // gridWidth 为绘图区宽度（像素）；xaxis 为合并后的横轴配置
    prepare(series, xaxis, gridWidth) {
      const fixed = Number.isFinite(xaxis?.min) && Number.isFinite(xaxis?.max)
      const win = fixed ? [xaxis.min, xaxis.max] : extent(series)
      const now = performance.now()
      let out = { series, extra: null }
      if (win && prev?.win) {
        const span = win[1] - win[0], pspan = prev.win[1] - prev.win[0]
        const delta = win[1] - prev.win[1]
        if (span > 0 && Math.abs(span - pspan) <= span * 0.02 && delta > 0 && delta <= span / 4) {
          isLive = true
          // 左边缘补上一格被挤掉的旧点（画在时间窗左侧、被裁掉），滑动开始时左边不会露出空白
          const padded = series.map((s, i) => {
            const d = s?.data, old = prev.series?.[i]?.data
            if (!Array.isArray(d) || !d.length || !Array.isArray(d[0]) || !Array.isArray(old)) return s
            const head = old.filter((p) => Array.isArray(p) && p[0] < d[0][0] && p[0] >= win[0] - delta * 2)
            return head.length ? { ...s, data: [...head, ...d] } : s
          })
          out = { series: padded, extra: null }
          const px = gridWidth > 0 ? (delta / span) * gridWidth : 0
          const skip = reduce?.matches || document.hidden || !visible || !px || now - lastAt > delta * 3
          if (skip) stop()
          else {
            let from = offsetAt(now) + px
            if (from > px * 2.5) from = px
            anim = { from, start: now, dur: Math.min(10000, Math.max(300, delta)), wrote: now }
            write(from) // 重画后的新元素在 fixClip 里补上同样的位移，第一帧就已经挪好，不会闪一下
            if (!raf) raf = requestAnimationFrame(loop)
          }
        } else stop()
      }
      // 实时滚动的图：关闭 ApexCharts 自带动画；没有指定横轴范围的（如小图）按不含补点的数据范围固定横轴
      if (isLive) out.extra = { chart: { animations: { enabled: false } }, ...(fixed || !win ? {} : { xaxis: { min: win[0], max: win[1] } }) }
      prev = { win, series }
      lastAt = now
      return out
    },
    // 每次绘制完：把裁剪从每条路径挪到外层的系列组上，曲线组才能在裁剪框里平移（裁剪留在路径上会跟着一起移动）
    fixClip(root) {
      if (!isLive || !root) return
      for (const g of root.querySelectorAll('.apexcharts-plot-series')) {
        const p = g.querySelector('.apexcharts-series > path[clip-path]')
        if (!p) continue
        g.setAttribute('clip-path', p.getAttribute('clip-path'))
        for (const x of g.querySelectorAll('.apexcharts-series > path[clip-path]')) x.removeAttribute('clip-path')
      }
      targets = [...root.querySelectorAll('.apexcharts-plot-series > .apexcharts-series, .apexcharts-xaxis-texts-g')]
      if (shown && shown !== '0px') apply(shown)
    },
  }
}
