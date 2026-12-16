<template>
  <!-- 观看者：正在看这个频道的终端（名称、IP、观看方式、开始时间、已看多久）。只给管理员和工程（前台看不到房间终端的地址）。
       组播的终端来自 IGMP 报告，同一网段的终端可能互相抑制报告，只能看到一部分 -->
  <div class="vw">
    <div v-if="list.length" class="tbl-wrap">
      <table class="tbl">
        <thead>
          <tr><th>{{ mt('vw.name') }}</th><th>{{ mt('vw.ip') }}</th><th>{{ mt('vw.kind') }}</th><th>{{ mt('vw.since') }}</th><th>{{ mt('vw.watched') }}</th></tr>
        </thead>
        <tbody>
          <tr v-for="(v, i) in list" :key="i">
            <td :title="v.mac || ''"><b v-if="v.box">{{ v.box }}</b><span v-if="v.box && v.name" class="faint"> · </span>{{ v.name || (v.box ? '' : '—') }}</td>
            <td class="mono">{{ v.ip }}</td>
            <td>{{ mt('vw.kind_' + v.kind) }}<span v-if="v.iface" class="faint">（{{ v.iface }}）</span></td>
            <td>{{ datetime(v.since) }}</td>
            <td>{{ durationText(Math.max(0, now - v.since)) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else class="hint">{{ error || mt('vw.none') }}</div>
    <div v-if="list.length && !list.some((v) => v.name)" class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('vw.name_hint') }}</span></div>
    <div v-if="list.some((v) => v.kind === 'multicast')" class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('vw.mc_hint') }}</span></div>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'
import { Icon, datetime, durationText, errText, moduleApi, moduleT, usePoll } from '@zq/sdk'

const props = defineProps({ id: String })
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const list = ref([])
const error = ref('')
const now = ref(Math.floor(Date.now() / 1000))

async function load() {
  if (!props.id) return
  try {
    list.value = await api.get(`/channels/${props.id}/viewers`)
    error.value = ''
  } catch (e) { error.value = errText(e) }
  now.value = Math.floor(Date.now() / 1000)
}
watch(() => props.id, () => { list.value = []; load() }, { immediate: true })
usePoll(load, 5000, { immediate: false })
</script>

<style scoped>
.vw { display: flex; flex-direction: column; gap: 8px; }
</style>
