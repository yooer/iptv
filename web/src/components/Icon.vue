<template>
  <span class="zq-icon" :data-i="name" :style="{ width: size + 'px', height: size + 'px' }" v-html="svg" aria-hidden="true" />
</template>

<script setup>
import { computed } from 'vue'

const files = import.meta.glob('../icons/*.svg', { query: '?raw', import: 'default', eager: true })
const icons = Object.fromEntries(Object.entries(files).map(([k, v]) => [k.slice(9, -4), v]))

const props = defineProps({ name: { type: String, required: true }, size: { type: Number, default: 20 } })
const svg = computed(() => icons[props.name] || icons['puzzle'])
</script>
