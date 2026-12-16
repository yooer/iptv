<template>
  <teleport to="body">
    <!-- 编辑抽屉：从右侧滑出（手机全屏），头部标题 + 可滚动内容 + 底部按钮区（#footer）。
         只能点按钮关闭：点遮罩或按 Esc 只晃一下提示。在抽屉里再打开一个 Drawer 就是二级抽屉：
         叠在上面，左上角显示“返回”，下层向左让出一点；关闭二级抽屉回到下层，内容和滚动位置不变。 -->
    <Transition name="fade">
      <div v-if="open" class="scrim show" :class="{ clear: depth > 0 }" :style="{ zIndex: 70 + depth * 2 }" @mousedown.self="nudge" />
    </Transition>
    <Transition name="dr" @after-enter="focusFirst">
      <div v-if="open" ref="el" class="drawer show" :class="[size, { under: covered, nudge: nudging }]" :style="{ zIndex: 71 + depth * 2 }"
        role="dialog" aria-modal="true" :aria-labelledby="hid" tabindex="-1" @animationend="nudging = false">
        <div class="dr-h">
          <button v-if="depth > 0" type="button" class="dr-back" @click="close"><Icon name="chevron-left" :size="16" />{{ backText || $t('common.back') }}</button>
          <span v-else-if="icon" class="dr-ic"><Icon :name="icon" :size="20" /></span>
          <div class="dr-tt">
            <h3 :id="hid">{{ title }}</h3>
            <p v-if="sub">{{ sub }}</p>
            <!-- #tags：标题、说明下面的一排状态标签（终端详情的“在线 / 已限速”） -->
            <div v-if="$slots.tags" class="dr-tags"><slot name="tags" /></div>
          </div>
          <slot name="head" />
          <button type="button" class="icon-btn" :aria-label="$t('common.close')" @click="close"><Icon name="x" /></button>
        </div>
        <div ref="body" class="dr-b"><slot /></div>
        <div v-if="$slots.footer" class="dr-foot"><slot name="footer" /></div>
      </div>
    </Transition>
  </teleport>
</template>

<script setup>
import { ref, watch } from 'vue'
import Icon from './Icon.vue'
import { useOverlay } from '../overlay'

const props = defineProps({
  open: Boolean,
  title: String,
  sub: String, // 标题下的一行说明
  icon: String, // 标题前的图标（web/src/icons 里的名字）
  size: String, // wide：宽抽屉（640px）
  backText: String, // 二级抽屉“返回”按钮的文字
})
const emit = defineEmits(['close'])
const el = ref(null)
const body = ref(null)
const hid = 'dr-' + Math.random().toString(36).slice(2, 8)
const close = () => emit('close')

const nudging = ref(false)
function nudge() {
  nudging.value = false
  requestAnimationFrame(() => { nudging.value = true })
}
const { depth, covered } = useOverlay('drawer', () => props.open, nudge)

// 打开时记住原来的焦点，关闭后还回去；电脑上自动聚焦第一个输入框（手机上不弹键盘）
let back = null
watch(() => props.open, (v) => {
  if (v) back = document.activeElement
  else if (back?.focus && document.contains(back)) back.focus({ preventScroll: true })
})
function focusFirst() {
  if (!el.value) return
  const f = innerWidth > 760 && body.value?.querySelector('input:not([type=checkbox]):not([type=radio]):not([type=file]):not([disabled]), select:not([disabled]), textarea:not([disabled])')
  ;(f || el.value).focus({ preventScroll: true })
}
</script>
