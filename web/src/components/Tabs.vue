<template>
  <!-- 页签：放在卡片顶部或页面顶部（flush），当前项下面一条主色线；右侧可放按钮（#right 插槽）。v-model 为当前页签的 value -->
  <div class="tabs" :class="{ flush }">
    <div class="tabs-l" role="tablist">
      <button v-for="o in opts" :key="String(o.value)" type="button" role="tab" :aria-selected="o.value === modelValue" :class="{ on: o.value === modelValue }"
        :disabled="o.disabled" @click="pick(o.value)">
        <Icon v-if="o.icon" :name="o.icon" :size="15" />{{ o.label }}<em v-if="o.count != null">{{ o.count }}</em>
      </button>
    </div>
    <div v-if="$slots.right" class="tabs-r"><slot name="right" /></div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from './Icon.vue'
import { normOptions } from './opts'

// items：字符串数组，或 [{ value, label, count, icon, disabled }]；flush：不在卡片里时去掉左右内边距
const props = defineProps({ modelValue: [String, Number], items: { type: Array, default: () => [] }, flush: Boolean })
const emit = defineEmits(['update:modelValue', 'change'])
const opts = computed(() => normOptions(props.items))
function pick(v) {
  if (v === props.modelValue) return
  emit('update:modelValue', v)
  emit('change', v)
}
</script>
