<template>
  <!-- 运行状态抽屉的“回放”一节（IPTV 1.3.1，用户 2026-12-10 定）：回放方式；网关录制的录制状态、最早能看、已录大小、
       最近 24 小时中断几处、硬盘跟不上丢了多少；运营商回看的可回看天数和按模板拼出的地址例子。数据来自 GET /replay，每 30 秒刷新 -->
  <div v-if="c">
    <KV :items="items" label-width="96px">
      <template #state>
        <StatusDot :level="c.recording ? 'ok' : 'off'">{{ mt(c.recording ? 'rp.st_recording' : 'rp.st_stopped') }}</StatusDot>
        <div v-if="!c.recording && st.reason" class="hint">{{ mt('rp.reason_' + st.reason) }}</div>
      </template>
      <template #gaps>
        <span :class="{ 'warn-t': c.gaps }">{{ c.gaps ? mt('rp.gaps_n', { n: c.gaps }) : mt('rp.gaps_none') }}</span>
        <span v-if="c.dropped" class="warn-t"> · {{ mt('rp.dropped', { n: c.dropped }) }}</span>
      </template>
    </KV>
    <div v-if="c.example" class="fld">
      <label>{{ mt('rp.example_label') }}</label>
      <div class="inl"><input class="inp mono" :value="c.example" readonly :aria-label="mt('rp.example_label')" /><CopyButton :text="c.example" /></div>
    </div>
    <div class="hint">{{ mt(c.mode === 'record' ? 'rp.panel_hint_record' : 'rp.panel_hint_operator') }}</div>
  </div>
  <div v-else-if="loaded" class="hint">{{ mt('rp.panel_none') }}</div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { CopyButton, KV, StatusDot, bytes, datetime, moduleApi, moduleT, relTime, usePoll } from '@zq/sdk'

const props = defineProps({ id: { type: String, required: true } })
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const st = ref({})
const loaded = ref(false)
async function load() {
  try { st.value = await api.get('/replay'); loaded.value = true } catch { /* 下次再取 */ }
}
usePoll(load, 30000)

const c = computed(() => (st.value.channels || []).find((x) => x.id === props.id))
const items = computed(() => {
  const x = c.value
  if (!x) return []
  const days = [mt('rp.col_days'), mt('rp.days_n', { n: x.days })]
  if (x.mode !== 'record') return [[mt('rp.col_mode'), mt('rp.mode_operator')], days]
  return [
    [mt('rp.col_mode'), mt('rp.mode_record')],
    [mt('rp.col_state'), '', 'state'],
    days,
    [mt('rp.col_from'), x.first ? `${datetime(x.first)}（${relTime(x.first)}）` : mt('rp.from_none')],
    [mt('rp.col_size'), bytes(x.bytes || 0)],
    [mt('rp.gaps'), '', 'gaps'],
  ]
})
</script>
