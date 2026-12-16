<template>
  <!-- 单行 IP 输入：kind 为 ip / host / mask / cidr / ip-or-cidr / server，格式错误时红框 + 提示（离开输入框后才提示） -->
  <div class="zq-field">
    <input v-bind="$attrs" :value="modelValue" class="inp num" :class="{ err: shown }" :aria-invalid="shown" :placeholder="placeholder"
      inputmode="decimal" autocomplete="off" spellcheck="false" @input="onInput" @blur="touched = true" />
    <div v-if="shown" class="err-msg">{{ $t(error) }}</div>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, ref } from 'vue'
import { check } from '../validate'

defineOptions({ inheritAttrs: false })
const props = defineProps({
  modelValue: { type: String, default: '' },
  kind: { type: String, default: 'host' },
  required: Boolean,
  min: Number, // 掩码、位数的最小值
  max: Number,
  placeholder: String,
})
const emit = defineEmits(['update:modelValue'])
const touched = ref(false)
const error = computed(() => check(props.kind, props.modelValue, { required: props.required, min: props.min, max: props.max }))
const shown = computed(() => touched.value && !!error.value)
const onInput = (e) => emit('update:modelValue', e.target.value.trim())

const form = inject('zqForm', null)
if (form) onUnmounted(form.register({ valid: () => !error.value, touch: () => (touched.value = true) }))
</script>
