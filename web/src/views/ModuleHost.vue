<template>
  <!-- 模块页面：加载 /m-assets/<模块>/index.js，按路由显示对应页面；模块确实没有该页面时显示“开发中”；
       页面包下载失败（证书换了、网络中断）时显示“页面加载失败”和刷新按钮。
       只在换页面（path）时重建；同一页面只改查询参数（?tab=、?mac=）时不重建，页面自己监视 route.query -->
  <component v-if="page" :is="page" :key="route.path" />
  <ModulePending v-else-if="state === 'missing'" />
  <LoadFailed v-else-if="state === 'failed' || (state === 'loading' && conn.down)" :path="route.fullPath" />
  <div v-else class="empty" role="status" :aria-label="$t('common.loading')"><Icon name="refresh" :size="20" class="zq-spin" /></div>
</template>

<script setup>
import { markRaw, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import ModulePending from './ModulePending.vue'
import LoadFailed from './LoadFailed.vue'
import Icon from '../components/Icon.vue'
import { session } from '../session'
import { loadModule } from '../modload'
import { conn } from '../api'

const route = useRoute()
const page = shallowRef(null)
const state = ref('loading')

watch(() => [route.params.module, route.params.page, session.modules], async ([name, p]) => {
  const manifest = session.modules.find((m) => m.name === name)
  if (!manifest) { state.value = session.modules.length ? 'missing' : 'loading'; page.value = null; return }
  if (!manifest.web) { state.value = 'missing'; page.value = null; return }
  const def = await loadModule(name, manifest)
  if (def?.failed) { state.value = 'failed'; page.value = null; return }
  const comp = def?.pages?.[p]
  page.value = comp ? markRaw(comp) : null
  state.value = comp ? 'ready' : 'missing'
}, { immediate: true })
</script>
