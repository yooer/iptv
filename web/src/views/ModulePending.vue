<template>
  <div class="card"><Empty icon="puzzle" :title="title" :sub="$t('modules.pending', { module: moduleTitle })" /></div>
</template>

<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import Empty from '../components/Empty.vue'
import { session } from '../session'
import { t, tm } from '../i18n'

const route = useRoute()
const mod = computed(() => session.modules.find((m) => m.name === route.params.module))
const moduleTitle = computed(() => (mod.value ? tm(mod.value, mod.value.title) : route.params.module))
const title = computed(() => {
  const item = mod.value?.menu?.find((i) => i.path === route.path)
  return item ? tm(mod.value, item.title) : t('modules.page')
})
</script>
