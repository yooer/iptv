<template>
  <!-- 子网掩码：下拉框列出全部合法掩码 /32–/1（显示为“255.255.255.0 (/24)”），各页面一样，不提供自定义输入（决定 2026-11-23）。
       值为点分格式。min–max 是这个位置允许的位数：选了范围外的掩码时提示“这里的子网掩码应在 /min 到 /max 之间”，表单不能提交。
       已保存的值不在列表里时（旧版本或命令行写的）作为额外一项显示，并提示不正确。 -->
  <div class="zq-field">
    <select :id="$attrs.id" class="sel" :class="[$attrs.class, { err: !!error }]" :aria-invalid="!!error"
      :value="modelValue" @change="onSelect" @blur="touched = true">
      <option v-if="!required || !modelValue" value="" :disabled="required">{{ placeholder || t('mask.choose') }}</option>
      <option v-if="odd" :value="modelValue">{{ modelValue }}</option>
      <option v-for="o in OPTIONS" :key="o.mask" :value="o.mask">{{ o.mask }} (/{{ o.bits }})</option>
    </select>
    <div v-if="error" class="err-msg">{{ error }}</div>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, ref } from 'vue'
import { t } from '../i18n'
import { MASKS, maskError } from '../validate.js'

defineOptions({ inheritAttrs: false })
const props = defineProps({
  modelValue: { type: String, default: '' },
  min: { type: Number, default: 8 }, // 这里允许的最小位数（最大的网段）
  max: { type: Number, default: 30 },
  required: Boolean,
  placeholder: String,
})
const emit = defineEmits(['update:modelValue'])

const OPTIONS = MASKS
const odd = computed(() => !!props.modelValue && !OPTIONS.some((o) => o.mask === props.modelValue))
const check = () => {
  const k = maskError(props.modelValue, props.min, props.max, props.required)
  return k && t(k, { min: props.min, max: props.max })
}
// 必填在离开或提交后才提示；范围、格式错误一选上就提示
const touched = ref(false)
const error = computed(() => {
  const e = check()
  return e && (props.modelValue || touched.value) ? e : ''
})
const form = inject('zqForm', null)
if (form) onUnmounted(form.register({ valid: () => !check(), touch: () => (touched.value = true) }))

function onSelect(e) {
  touched.value = true
  emit('update:modelValue', e.target.value)
}
</script>
