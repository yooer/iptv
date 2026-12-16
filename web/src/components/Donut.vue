<template>
  <!-- 环形图（ApexCharts）：悬停放大该块并在中心显示数值和占比；图例由我们自己排在图右侧（窄屏在下方），紧挨图形；
       items 为空时显示空环和提示 -->
  <div class="zq-donut">
    <div class="zq-donut-chart">
      <ApexChart v-if="items.length" type="donut" :height="210" :series="series" :options="options" />
      <svg v-else viewBox="0 0 120 120" class="zq-donut-svg" role="img">
        <circle cx="60" cy="60" r="46" fill="none" class="zq-donut-ring" stroke-width="14" />
        <text x="60" y="58" text-anchor="middle" class="zq-donut-total">{{ center }}</text>
        <text x="60" y="76" text-anchor="middle" class="zq-donut-sub">{{ sub }}</text>
      </svg>
    </div>
    <ul v-if="items.length" class="zq-donut-legend">
      <li v-for="x in items" :key="x.label"><span class="zq-donut-dot" :style="{ background: x.color }" /><span class="zq-donut-name">{{ x.label }}</span><span class="zq-donut-val num">{{ x.text }}</span></li>
    </ul>
    <div v-else class="zq-donut-empty">{{ empty }}</div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import ApexChart from './ApexChart.vue'

const props = defineProps({
  items: { type: Array, default: () => [] }, // [{ label, value, color, text }]；color 可写设计变量，如 'var(--s-up)'
  center: { type: String, default: '-' },
  sub: String,
  empty: String,
})
const series = computed(() => props.items.map((x) => x.value))
const options = computed(() => ({
  labels: props.items.map((x) => x.label),
  colors: props.items.map((x) => x.color),
  stroke: { width: props.items.length > 1 ? 2 : 0, colors: ['var(--surface)'] },
  legend: { show: false },
  plotOptions: { pie: { expandOnClick: true, donut: { size: '72%', labels: { show: true,
    name: { show: true, fontSize: '12px', color: 'var(--text-3)', offsetY: 18 },
    value: { show: true, fontSize: '17px', fontWeight: 600, color: 'var(--text)', offsetY: -12, formatter: (v, o) => props.items[o?.config?.series ? o.seriesIndex : 0]?.text ?? v },
    total: { show: true, showAlways: false, label: props.sub || '', fontSize: '12px', color: 'var(--text-3)', formatter: () => props.center } } } } },
  tooltip: { y: { formatter: (v, o) => props.items[o.seriesIndex]?.text ?? v } },
  states: { hover: { filter: { type: 'darken', value: 0.08 } } },
}))
</script>

<style scoped>
.zq-donut { display: flex; align-items: center; gap: 12px 24px; flex-wrap: wrap; }
.zq-donut-chart { flex: 0 0 220px; width: 220px; }
.zq-donut-svg { width: 180px; height: 180px; margin: 0 20px; }
.zq-donut-ring { stroke: var(--line); }
.zq-donut-total { font-size: 15px; fill: var(--accent); }
.zq-donut-sub { font-size: 8px; fill: var(--text-3); }
.zq-donut-empty { color: var(--text-3); font-size: var(--fs-13); max-width: 200px; }
.zq-donut-legend { list-style: none; margin: 0; padding: 0; flex: 1 1 200px; max-width: 360px; max-height: 210px; overflow-y: auto; font-size: 13px; }
.zq-donut-legend li { display: flex; align-items: center; gap: 8px; padding: 5px 4px; border-bottom: 1px dashed var(--line); }
.zq-donut-legend li:last-child { border-bottom: 0; }
.zq-donut-dot { width: 8px; height: 8px; border-radius: 50%; flex: none; }
.zq-donut-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.zq-donut-val { color: var(--text-2); white-space: nowrap; }
@media (max-width: 760px) { .zq-donut { justify-content: center; } .zq-donut-legend { max-width: none; } }
</style>
