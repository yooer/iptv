<template>
  <!-- 需要确认的开关：关闭（停用）时先二次确认，off-message 为空时直接切换；on-message 不为空时打开也先确认（有风险的开关）。
       action(新值) 执行切换，成功后 v-model 更新 -->
  <label class="check-row" :class="$attrs.class">
    <span class="sw"><input :id="id" type="checkbox" role="switch" :checked="modelValue" :aria-checked="modelValue" :disabled="disabled || busy" :aria-label="label" @change="flip" /><span /></span>
    <span v-if="$slots.default"><slot /></span>
  </label>
  <Modal :open="open" :title="$t('common.please_confirm')" size="sm" @close="open = false">
    <p>{{ want ? onMessage : offMessage }}</p>
    <template #footer>
      <button type="button" class="btn ghost" @click="open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn dg" :class="{ busy }" :disabled="busy" @click="apply(want)">{{ $t('common.ok') }}</button>
    </template>
  </Modal>
</template>

<script setup>
import { ref } from 'vue'
import Modal from './Modal.vue'

defineOptions({ inheritAttrs: false })
// id：转发到内部的 input（外面的 <label for> 能点到开关）
const props = defineProps({ modelValue: Boolean, offMessage: String, onMessage: String, action: Function, disabled: Boolean, label: String, id: String })
const emit = defineEmits(['update:modelValue'])
const open = ref(false)
const busy = ref(false)
const want = ref(false) // 确认框要切换到的值
// 不能用 click.prevent：浏览器会在事件结束后把勾选状态恢复成点击前的样子，覆盖掉 Vue 的更新，
// 导致开关显示和实际状态不一致。这里先把勾选状态还原为当前值，切换成功后由 v-model 更新显示。
function flip(e) {
  const v = e.target.checked
  e.target.checked = props.modelValue
  want.value = v
  if ((props.modelValue && !v && props.offMessage) || (!props.modelValue && v && props.onMessage)) open.value = true
  else apply(v)
}
async function apply(v) {
  busy.value = true
  try {
    if (props.action) await props.action(v)
    emit('update:modelValue', v)
  } catch { /* action 自己提示错误 */ } finally {
    busy.value = false
    open.value = false
  }
}
</script>
