<template>
  <!-- 顶栏按钮 + 弹出面板（云平台、版本升级、通知共用）：同一时间只开一个；点面板外、按 Esc 或再点按钮关闭；
       宽屏贴着按钮右对齐，手机宽度占满屏宽。dot：按钮右上角状态点（ok / bad / off）；pip：有新版本的点；count：数字角标（颜色、描边见 styles/shell.css） -->
  <div ref="el" class="zq-tp-wrap" :class="{ 'zq-only-wide': wideOnly }">
    <button type="button" class="icon-btn" :aria-label="label" :title="open ? null : label" :aria-expanded="open" aria-haspopup="dialog" @click="toggle">
      <Icon :name="icon" />
      <span v-if="dot" class="cs" :class="dot" />
      <span v-if="pip" class="pip" />
      <!-- 数字包一层：按字形的大写高度裁掉行内留白后上下居中（shell.css），不同字体下数字都在圆圈正中 -->
      <span v-if="count" class="count" :class="countClass"><i>{{ count > 99 ? '99+' : count }}</i></span>
    </button>
    <div v-if="open" class="pop zq-tp" :class="popClass" role="dialog" :aria-label="title" tabindex="-1" @keydown.esc="close(true)">
      <slot :close="close" />
    </div>
  </div>
</template>

<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Icon from '../components/Icon.vue'
import { openPop } from './toppop'

const props = defineProps({
  id: { type: String, required: true }, icon: String, label: String, title: String,
  dot: String, pip: Boolean, count: Number, countClass: String, popClass: String, wideOnly: Boolean,
})
const emit = defineEmits(['open'])
const el = ref(null)
const open = ref(false)
const route = useRoute()

watch(openPop, (v) => { open.value = v === props.id })
async function toggle() {
  openPop.value = open.value ? '' : props.id
  if (openPop.value) {
    emit('open')
    await nextTick()
    el.value?.querySelector('.zq-tp')?.focus({ preventScroll: true })
  }
}
function close(focus) {
  if (openPop.value === props.id) openPop.value = ''
  if (focus) el.value?.querySelector('.icon-btn')?.focus()
}
function onDoc(e) { if (open.value && el.value && !el.value.contains(e.target)) close() }
watch(() => route.fullPath, () => close())
onMounted(() => document.addEventListener('click', onDoc))
onBeforeUnmount(() => { document.removeEventListener('click', onDoc); close() })
defineExpose({ close })
</script>
