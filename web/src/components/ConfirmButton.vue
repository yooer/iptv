<template>
  <!-- 需要二次确认的按钮：删除、清空、停用、恢复、升级、重启、可能断网的操作。确认框只能用按钮关闭。
       btn-class 默认是表格行内的红色文字链接；danger=false 时确认按钮为主色（非破坏性操作） -->
  <button type="button" :class="btnClass" :disabled="busy || disabled" :title="title" @click="ask">
    <slot />
  </button>
  <Modal :open="open" :title="title || $t('common.please_confirm')" :size="lines.length ? '' : 'sm'" @close="open = false">
    <p>{{ message }}</p>
    <!-- details：打开时再查询的补充说明（如“删除后会受影响的配置”），每项一行 -->
    <div v-if="loading" class="muted">{{ $t('common.loading') }}</div>
    <Note v-else-if="lines.length" kind="warn" :title="detailsTitle">
      <ul class="cb-lines">
        <li v-for="(l, i) in lines" :key="i">{{ l }}</li>
      </ul>
    </Note>
    <template #footer>
      <button type="button" class="btn ghost" @click="open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn" :class="[danger ? 'dg' : 'pri', { busy }]" :disabled="busy || loading" @click="confirm">{{ okText || $t('common.ok') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { ref } from 'vue'
import Modal from './Modal.vue'
import Note from './Note.vue'

const props = defineProps({
  message: String,
  btnClass: { type: String, default: 'btn link danger' },
  action: Function,
  disabled: Boolean,
  details: Function, // () => Promise<string[]>：打开确认框时调用，结果逐行显示在说明下面
  detailsTitle: String,
  title: String, // 确认框标题，默认“请确认”
  okText: String, // 确认按钮文字，默认“确定”
  danger: { type: Boolean, default: true },
})
const open = ref(false)
const busy = ref(false)
const loading = ref(false)
const lines = ref([])
async function ask() {
  open.value = true
  lines.value = []
  if (!props.details) return
  loading.value = true
  try { lines.value = (await props.details()) || [] } catch { lines.value = [] } finally { loading.value = false }
}
async function confirm() {
  busy.value = true
  try { await props.action() } finally { busy.value = false; open.value = false }
}
</script>

<style scoped>
.cb-lines { margin: 4px 0 0; padding-left: 16px; }
</style>
