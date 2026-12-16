<template>
  <!-- 分段选择（实时 / 今日 / 近 7 天、列表筛选等）：v-model 为选中项的 value；选项可带数量（count） -->
  <div class="seg" :class="size" role="tablist">
    <button v-for="o in opts" :key="String(o.value)" type="button" role="tab" :aria-selected="o.value === modelValue" :class="{ on: o.value === modelValue }"
      :disabled="o.disabled" @click="pick(o.value)">
      <Icon v-if="o.icon" :name="o.icon" :size="14" />{{ o.label }}<em v-if="o.count != null">{{ o.count }}</em>
    </button>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'
import { normOptions } from './opts'

// options：字符串数组，或 [{ value, label, count, icon, disabled }]；size：sm 为小号
const props = defineProps({ modelValue: [String, Number, Boolean], options: { type: Array, default: () => [] }, size: String })
const emit = defineEmits(['update:modelValue', 'change'])
const opts = computed(() => normOptions(props.options))
function pick(v) {
  if (v === props.modelValue) return
  emit('update:modelValue', v)
  emit('change', v)
}
</script>
