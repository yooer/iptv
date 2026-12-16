<template>
  <!-- MAC 地址输入：离开输入框时统一为大写冒号格式 -->
  <div class="zq-field">
    <input v-bind="$attrs" :value="modelValue" class="inp mono" :class="{ err: shown }" :aria-invalid="shown"
      :placeholder="placeholder || 'AA:BB:CC:00:11:22'" autocomplete="off" spellcheck="false"
      @input="(e) => emit('update:modelValue', e.target.value.trim())" @blur="onBlur" />
    <div v-if="shown" class="err-msg">{{ $t(error) }}</div>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, ref } from 'vue'
import { check, isMAC, normMAC } from '../validate'

defineOptions({ inheritAttrs: false })
const props = defineProps({ modelValue: { type: String, default: '' }, required: Boolean, placeholder: String })
const emit = defineEmits(['update:modelValue'])
const touched = ref(false)
const error = computed(() => check('mac', props.modelValue, { required: props.required }))
const shown = computed(() => touched.value && !!error.value)
function onBlur() {
  touched.value = true
  if (isMAC(props.modelValue)) emit('update:modelValue', normMAC(props.modelValue))
}
const form = inject('zqForm', null)
if (form) onUnmounted(form.register({ valid: () => !error.value, touch: () => (touched.value = true) }))
</script>
