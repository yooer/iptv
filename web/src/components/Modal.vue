<template>
  <teleport to="body">
    <!-- 确认类小弹窗：只能点按钮关闭；点遮罩或按 Esc 只给弹窗一个抖动提示（样式见 styles/overlay.css）。
         编辑表单请用 Drawer（抽屉）。 -->
    <div v-if="open" class="modal-wrap" @mousedown.self="nudge">
      <div class="modal" :class="[size, { nudge: nudging }]" role="dialog" aria-modal="true" :aria-label="title" @animationend="nudging = false">
        <div class="modal-h">
          <h3>{{ title }}</h3>
          <button type="button" class="icon-btn" :aria-label="$t('common.close')" @click="close"><Icon name="x" /></button>
        </div>
        <div class="modal-b"><slot /></div>
        <div v-if="$slots.footer" class="modal-f"><slot name="footer" /></div>
      </div>
    </div>
  </teleport>
</template>

<script setup>
import { ref } from 'vue'
import Icon from './Icon.vue'
import { useOverlay } from '../overlay'

// size：sm / lg / xl，不传为默认宽度
const props = defineProps({ open: Boolean, title: String, size: String })
const emit = defineEmits(['close'])
const close = () => emit('close')
const nudging = ref(false)
function nudge() {
  nudging.value = false
  requestAnimationFrame(() => { nudging.value = true })
}
useOverlay('modal', () => props.open, nudge)
</script>
