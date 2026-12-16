<template>
  <!-- 网络拓扑（首页）：按列从左到右排节点（外网线路 → 网关 → 内网 / VLAN → 在线终端），节点之间画曲线（动态图形，用 svg 绘制）。
       columns：[{ key, title }]；nodes：[{ id, col, title, sub, extra: [行], icon, level（ok/warn/bad/off）, to, kind（card / big / pill）, badge }]；
       edges：[{ from, to, label, level }]。点节点跳到 to。窄屏时整张图在卡片里横向滚动 -->
  <div class="zq-topo-wrap">
    <div ref="box" class="zq-topo" :style="{ height: H + 34 + 'px' }">
      <div v-for="(c, i) in columns" :key="c.key" class="zq-topo-col" :style="{ left: colX(i) + 'px', width: colW + 'px' }">{{ c.title }}</div>
      <svg class="zq-topo-svg" :width="W" :height="H" :style="{ top: '34px' }" aria-hidden="true">
        <path v-for="e in paths" :key="e.key" :d="e.d" class="zq-topo-edge" :class="e.level" />
      </svg>
      <span v-for="e in paths.filter((x) => x.label)" :key="e.key + 'l'" class="zq-topo-el" :class="e.level"
        :style="{ left: e.lx + 'px', top: e.ly + 34 + 'px' }">{{ e.label }}</span>
      <component :is="n.to ? 'router-link' : 'div'" v-for="n in placed" :key="n.id" :to="n.to" class="zq-topo-n" :class="['k-' + (n.kind || 'card'), n.level]"
        :style="{ left: n.x + 'px', top: n.y + 34 + 'px', width: n.w + 'px', height: n.h + 'px' }">
        <span v-if="n.icon" class="zq-topo-ic"><Icon :name="n.icon" :size="n.kind === 'pill' ? 16 : 18" /></span>
        <span class="zq-topo-tx">
          <b class="trunc">{{ n.title }}</b>
          <small v-if="n.sub" class="trunc">{{ n.sub }}</small>
          <small v-for="(x, j) in n.extra || []" :key="j" class="trunc zq-topo-x" :class="{ gap: j === 0 }">{{ x }}</small>
        </span>
        <span v-if="n.level && n.kind !== 'pill'" class="zq-topo-st" :class="n.level" />
      </component>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from './Icon.vue'

const props = defineProps({ columns: { type: Array, default: () => [] }, nodes: { type: Array, default: () => [] }, edges: { type: Array, default: () => [] } })
const box = ref(null)
const W = ref(960)
let ro
onMounted(() => {
  ro = new ResizeObserver(() => { W.value = Math.max(720, box.value?.clientWidth || 960) })
  ro.observe(box.value)
})
onBeforeUnmount(() => ro?.disconnect())

const GAP = 16
const HEIGHT = { card: 64, big: 112, pill: 40 }
const n = computed(() => Math.max(1, props.columns.length))
const colW = computed(() => W.value / n.value)
const colX = (i) => i * colW.value
// 每列节点竖直居中；整张图的高度取最高的一列
const H = computed(() => {
  let h = 0
  for (let i = 0; i < n.value; i++) {
    const list = props.nodes.filter((x) => x.col === i)
    h = Math.max(h, list.reduce((s, x) => s + HEIGHT[x.kind || 'card'] + GAP, -GAP))
  }
  return Math.max(h, 120) + 8
})
const placed = computed(() => {
  const out = []
  for (let i = 0; i < n.value; i++) {
    const list = props.nodes.filter((x) => x.col === i)
    const total = list.reduce((s, x) => s + HEIGHT[x.kind || 'card'] + GAP, -GAP)
    let y = (H.value - total) / 2
    for (const x of list) {
      const h = HEIGHT[x.kind || 'card']
      const w = x.kind === 'pill' ? Math.min(120, colW.value - 24) : Math.min(x.kind === 'big' ? 250 : 230, colW.value - 40)
      out.push({ ...x, h, w, x: colX(i) + (x.kind === 'pill' ? 12 : 0), y })
      y += h + GAP
    }
  }
  return out
})
// 连线：从源节点右边中点到目标节点左边中点的三次贝塞尔曲线；标签放在曲线起点附近
const paths = computed(() => {
  const byId = Object.fromEntries(placed.value.map((x) => [x.id, x]))
  return props.edges.map((e, i) => {
    const a = byId[e.from], b = byId[e.to]
    if (!a || !b) return null
    const x1 = a.x + a.w, y1 = a.y + a.h / 2, x2 = b.x, y2 = b.y + b.h / 2
    const dx = Math.max(24, (x2 - x1) / 2)
    // 两列之间放不下文字时不显示标签（窄屏）
    const label = x2 - x1 >= 110 ? e.label : ''
    return { key: `${e.from}-${e.to}-${i}`, d: `M${x1} ${y1} C${x1 + dx} ${y1} ${x2 - dx} ${y2} ${x2} ${y2}`, level: e.level || '', label, lx: x1 + 6, ly: y1 + (y2 >= y1 ? 4 : -18) }
  }).filter(Boolean)
})
</script>
