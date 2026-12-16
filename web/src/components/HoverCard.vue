<template>
  <!-- 悬停详情浮层：默认插槽是触发元素，content 插槽是浮层；鼠标移入浮层时不消失；键盘聚焦（Tab）时也显示。
       placement：bottom（默认）/ top / bottom-start；block：根元素是块级 div（触发元素是整块内容、要占满宽度时用），默认是行内 span；
       fixed：浮层放到 body 下按屏幕位置定位（触发元素在横向滚动、overflow 隐藏的容器里时用，如 NicStrip），页面滚动时关闭。
       全局同一时刻最多显示一个：打开新的立即关掉旧的（快速划过多个网口、翻页、滑动时不会残留多张）；
       在别处按下鼠标或手指、窗口失去焦点时关闭；用鼠标点了触发元素（打开抽屉、跳转）后不再弹出，移开再移入才弹出 -->
  <component :is="block ? 'div' : 'span'" ref="root" class="zq-hover" :class="{ 'zq-hover-block': block }"
    @mouseenter="show" @mouseleave="leave" @focusin="focusIn" @focusout="hide" @pointerdown="press">
    <slot />
    <Teleport to="body" :disabled="!fixed">
      <div v-if="open" ref="pop" class="zq-hover-pop" :class="['zq-hover-' + placement, { 'zq-hover-fixed': fixed }]" :style="fixed ? pos : null" role="tooltip"
        @mouseenter="show" @mouseleave="hide"><slot name="content" /></div>
    </Teleport>
  </component>
</template>

<script>
// 当前显示的浮层（全局只有一个）：{ close, contains }
let current = null
if (typeof window !== 'undefined') {
  // 在浮层和触发元素以外按下（点别处、点翻页箭头、手机上点别的地方）、窗口失去焦点、页面隐藏：关闭
  document.addEventListener('pointerdown', (e) => { if (current && !current.contains(e.target)) current.close() }, true)
  window.addEventListener('blur', () => current?.close())
  document.addEventListener('visibilitychange', () => { if (document.hidden) current?.close() })
}
</script>

<script setup>
import { nextTick, onBeforeUnmount, reactive, ref } from 'vue'
const props = defineProps({ placement: { type: String, default: 'bottom' }, block: Boolean, fixed: Boolean })
const open = ref(false)
const root = ref(null)
const pop = ref(null)
const pos = reactive({ left: '0px', top: '0px' })
let timer
let pressed = false // 用鼠标点过触发元素：移开之前不再弹出

// fixed：按触发元素在屏幕上的位置放浮层，放不下时左右收进屏幕、下方放不下改到上方
async function place() {
  const r = root.value?.getBoundingClientRect()
  if (!r) return
  pos.left = r.left + 'px'
  pos.top = r.bottom + 6 + 'px'
  await nextTick()
  const p = pop.value?.getBoundingClientRect()
  if (!p) return
  let left = props.placement === 'bottom-start' ? r.left : r.left + r.width / 2 - p.width / 2
  left = Math.max(8, Math.min(innerWidth - p.width - 8, left))
  let top = props.placement === 'top' ? r.top - p.height - 6 : r.bottom + 6
  if (top + p.height > innerHeight - 8 && r.top - p.height - 6 > 8) top = r.top - p.height - 6
  pos.left = left + 'px'
  pos.top = top + 'px'
}
function onScroll(e) { if (!pop.value?.contains(e.target)) close() }

const self = {
  close: () => close(),
  contains: (el) => !!(root.value?.contains(el) || pop.value?.contains(el)),
}
// 立即关闭
function close() {
  clearTimeout(timer)
  open.value = false
  removeEventListener('scroll', onScroll, true)
  if (current === self) current = null
}
const show = () => {
  clearTimeout(timer)
  if (pressed) return
  if (current && current !== self) current.close()
  current = self
  if (open.value) return
  open.value = true
  if (props.fixed) { place(); addEventListener('scroll', onScroll, true) }
}
// 离开后稍等再关闭，鼠标从触发元素移到浮层的途中不会闪退
const hide = () => {
  clearTimeout(timer)
  timer = setTimeout(close, 150)
}
const leave = () => { pressed = false; hide() }
// 只有键盘聚焦才弹出（关闭抽屉后焦点回到网口等程序聚焦不弹出，避免没有鼠标却留着一张浮层）
function focusIn(e) {
  try { if (!e.target.matches(':focus-visible')) return } catch { /* 老浏览器不认识 :focus-visible：照常弹出 */ }
  show()
}
// 用鼠标点了触发元素（打开抽屉、跳转）：关掉浮层；手指点按仍然弹出（手机上没有悬停）
function press(e) {
  if (e.pointerType !== 'mouse' || pop.value?.contains(e.target)) return
  pressed = true
  close()
}
onBeforeUnmount(close)
</script>
