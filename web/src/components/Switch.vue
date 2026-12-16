<template>
  <!-- 开关：v-model 为布尔值；默认插槽是开关右侧的文字。需要关闭前确认时用 ConfirmSwitch -->
  <label class="check-row" :class="$attrs.class">
    <span class="sw"><input :id="id" type="checkbox" role="switch" :checked="modelValue" :aria-checked="modelValue" :disabled="disabled" :aria-label="label" @change="flip" /><span /></span>
    <span v-if="$slots.default"><slot /></span>
  </label>
</template>

<script setup>
defineOptions({ inheritAttrs: false })
// label：没有文字时给读屏用的说明
// id：转发到内部的 input（外面的 <label for> 能点到开关）
const props = defineProps({ modelValue: Boolean, disabled: Boolean, label: String, id: String })
const emit = defineEmits(['update:modelValue', 'change'])
function flip(e) {
  emit('update:modelValue', e.target.checked)
  emit('change', e.target.checked)
  // 父组件没有接受新值时（如校验不通过）显示回原状态
  e.target.checked = props.modelValue
}
</script>
