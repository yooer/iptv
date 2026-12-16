<template>
  <!-- 一键诊断：逐个源检查，每项给出 正常 / 注意 / 失败 和说明 -->
  <div class="form">
    <div class="inl">
      <button type="button" class="btn pri" :class="{ busy }" :disabled="busy" @click="run"><Icon name="stethoscope" :size="15" />{{ busy ? mt('diag.running') : mt('diag.run') }}</button>
      <span v-if="res" class="hint">{{ mt('diag.at', { time: datetime(res.at) }) }}</span>
    </div>
    <div class="hint">{{ mt('diag.hint') }}</div>
    <Note v-if="error" kind="bad">{{ error }}</Note>
    <div v-for="s in res?.sources || []" :key="s.index" class="subbox dg-src">
      <div class="dg-h">
        <Badge :kind="s.index ? 'line' : 'acc'">{{ sourceText(s.index) }}</Badge>
        <span class="mono trunc dg-url" :title="s.url">{{ s.url }}</span>
        <Badge :kind="LEVEL_BADGE[s.level]">{{ mt('diag.level_' + s.level) }}</Badge>
      </div>
      <div v-for="(it, i) in s.items" :key="i" class="dg-it">
        <StatusDot :level="LEVEL_DOT[it.level]">{{ itemText(it) }}</StatusDot>
        <div v-if="it.level === 'fail' && advice(it)" class="hint dg-adv">{{ advice(it) }}</div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'
import { Badge, Icon, Note, StatusDot, datetime, errText, moduleApi, moduleT, rate } from '@zq/sdk'
import { sourceText } from '../common.js'

const props = defineProps({ id: String })
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const res = ref(null)
const busy = ref(false)
const error = ref('')
const LEVEL_DOT = { ok: 'ok', warn: 'warn', fail: 'fault', skip: 'off' }
const LEVEL_BADGE = { ok: 'ok', warn: 'warn', fail: 'bad', skip: 'line' }
watch(() => props.id, () => { res.value = null; error.value = '' })

async function run() {
  busy.value = true
  error.value = ''
  try { res.value = await api.post(`/channels/${props.id}/diagnose`) } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

// 每项的文字：diag.<key>_<level>，个别项按参数换一条
function itemText(it) {
  const p = { ...(it.params || {}) }
  let key = `${it.key}_${it.level}`
  if (it.key === 'line') {
    if (it.level === 'ok' && !p.dev) key = 'line_auto'
    else if (p.reason) key = 'line_' + p.reason
  }
  if (it.key === 'keyframe' && it.level === 'warn' && !p.gop) key = 'keyframe_one'
  if (it.key === 'bitrate') p.rate = rate(p.bps || 0)
  if (it.key === 'service') p.provider = p.provider ? `（${p.provider}）` : ''
  if (it.key === 'url' && p.kind) p.kind = mt('diag.kind_' + p.kind)
  let text = mt('diag.' + key, p)
  if (it.error) text += errText(it.error)
  return text
}
// 失败时的建议：按拉流错误码
function advice(it) {
  if (it.key !== 'connect' || !it.error) return ''
  const k = 'diag.adv_' + it.error.code.replace('iptv.', '')
  const s = mt(k)
  return s === k || s.endsWith(k) ? mt('diag.adv_default') : s
}
</script>

<style scoped>
.dg-src { display: flex; flex-direction: column; gap: 6px; }
.dg-h { display: flex; align-items: center; gap: 8px; min-width: 0; }
.dg-url { flex: 1; min-width: 0; font-size: var(--fs-12); }
.dg-it > :first-child { overflow-wrap: anywhere; }
.dg-adv { margin-left: 18px; }
</style>
