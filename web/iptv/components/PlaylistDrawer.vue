<template>
  <!-- 频道列表地址（运行状态、频道管理的标题区打开）：装机时把地址填进机顶盒或扫码 -->
  <Drawer :open="open" icon="list" size="wide" :title="mt('pl.title')" :sub="mt('set.playlists_hint')" @close="emit('close')">
    <PlaylistLinks :port="port" :groups="groups" />
    <template #footer><button type="button" class="btn ghost" @click="emit('close')">{{ t('common.close') }}</button></template>
  </Drawer>
</template>

<script setup>
import { ref, watch } from 'vue'
import { Drawer, moduleApi, moduleT, t } from '@zq/sdk'
import PlaylistLinks from './PlaylistLinks.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const port = ref(5678)
const groups = ref([])
// 打开时取输出端口和分组（端口、分组可能刚改过）
watch(() => props.open, async (o) => {
  if (!o) return
  try {
    const [i, g] = await Promise.all([api.get('/info'), api.get('/groups')])
    port.value = i.port || 5678
    groups.value = g.map((x) => x.name)
  } catch { /* 用默认端口、不分组 */ }
})
</script>
