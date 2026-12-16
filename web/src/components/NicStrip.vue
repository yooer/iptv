<template>
  <!-- 网口横排（配合 NicPort）：宽屏一行最多 per-view 个（默认 6），多了用左右箭头翻；手机一屏 m-per-view 个（默认 3），左右滑动，下面圆点指示。
       默认插槽放 NicPort（或包着 NicPort 的 HoverCard，HoverCard 要加 fixed，否则浮层会被横排裁掉） -->
  <div class="zq-nics" :style="{ '--per': perView, '--mper': mPerView }">
    <button v-show="canL" type="button" class="zq-nics-arr l" :aria-label="$t('common.prev')" @click="step(-1)"><Icon name="chevron-left" :size="18" /></button>
    <div ref="track" class="zq-nics-track" @scroll.passive="sync"><slot /></div>
    <button v-show="canR" type="button" class="zq-nics-arr r" :aria-label="$t('common.next')" @click="step(1)"><Icon name="chevron-right" :size="18" /></button>
    <div v-if="pages > 1" class="zq-nics-dots">
      <button v-for="i in pages" :key="i" type="button" :class="{ on: i - 1 === page }" :aria-label="String(i)" @click="go(i - 1)" />
    </div>
  </div>
</template>

<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from './Icon.vue'

defineProps({ perView: { type: Number, default: 6 }, mPerView: { type: Number, default: 3 } })
const track = ref(null)
const canL = ref(false)
const canR = ref(false)
const pages = ref(1)
const page = ref(0)

// 按滚动位置更新箭头和圆点
function sync() {
  const el = track.value
  if (!el) return
  const w = el.clientWidth || 1
  canL.value = el.scrollLeft > 2
  canR.value = el.scrollLeft + w < el.scrollWidth - 2
  pages.value = Math.max(1, Math.ceil((el.scrollWidth - 2) / w))
  page.value = canR.value ? Math.round(el.scrollLeft / w) : pages.value - 1
}
function go(i) { track.value?.scrollTo({ left: i * track.value.clientWidth, behavior: 'smooth' }) }
function step(d) { go(page.value + d) }

let ro, mo
onMounted(async () => {
  await nextTick()
  sync()
  ro = new ResizeObserver(sync)
  ro.observe(track.value)
  // 子元素增减（网口列表刷新）时也重新计算
  mo = new MutationObserver(sync)
  mo.observe(track.value, { childList: true })
})
onBeforeUnmount(() => { ro?.disconnect(); mo?.disconnect() })
</script>
