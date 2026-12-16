<template>
  <!-- 导入频道：粘贴、上传文件或频道表地址（TXT / M3U），先预览再导入；重复的和有错误的跳过 -->
  <Drawer :open="open" icon="upload" size="wide" :title="mt('imp.title')" @close="emit('close')">
    <div class="form">
      <Seg v-model="from" :options="['paste', 'file', 'url'].map((k) => ({ value: k, label: mt('imp.' + k) }))" @change="preview = null" />
      <textarea v-if="from === 'paste'" v-model="text" class="inp mono" rows="8" :placeholder="mt('imp.paste_ph')" :aria-label="mt('imp.paste')" @input="preview = null" />
      <div v-if="from === 'file'" class="fld">
        <input type="file" class="inp" accept=".txt,.m3u,.m3u8,.csv,text/plain,text/csv" :aria-label="mt('imp.file')" @change="readFile" />
        <div class="hint">{{ fileName || mt('imp.file_hint') }}</div>
      </div>
      <input v-if="from === 'url'" v-model.trim="url" class="inp mono" placeholder="http://example.com/iptv.m3u" :aria-label="mt('imp.url')" @input="preview = null" />
      <div class="fld swrow">
        <div><label for="imp-direct">{{ mt('imp.direct') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('imp.direct_hint') }}</span></div></div>
        <Switch id="imp-direct" v-model="direct" :label="mt('imp.direct')" @update:model-value="preview = null" />
      </div>
      <template v-if="!direct">
      <div class="row2">
        <div class="fld">
          <label for="imp-bind">{{ mt('imp.bind') }}</label>
          <select id="imp-bind" v-model="bind" class="sel" @change="preview = null">
            <option value="">{{ mt('imp.no_bind') }}</option>
            <option v-for="d in uplinkDevs" :key="d" :value="'if:' + d">{{ d }}</option>
          </select>
        </div>
        <div class="fld">
          <label for="imp-bindu">{{ mt('imp.bind_unicast') }}</label>
          <select id="imp-bindu" v-model="bindUnicast" class="sel" @change="preview = null">
            <option value="">{{ mt('ch.bind_auto') }}</option>
            <optgroup v-if="wans.length" :label="mt('ch.bind_wan')">
              <option v-for="w in wans" :key="w.name" :value="'wan:' + w.name">{{ w.label }}</option>
            </optgroup>
            <optgroup v-if="uplinkDevs.length" :label="mt('ch.bind_uplink')">
              <option v-for="d in uplinkDevs" :key="d" :value="'if:' + d">{{ d }}</option>
            </optgroup>
          </select>
        </div>
      </div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('imp.bind_hint') }}</span></div>
      <div class="fld">
        <label>{{ mt('ch.run') }}</label>
        <Seg v-model="run" :options="[{ value: 'always', label: mt('run.always') }, { value: 'ondemand', label: mt('run.ondemand') }]" size="sm" />
      </div>
      <div class="fld swrow">
        <div><label for="imp-fast">{{ mt('ch.fast') }}</label></div>
        <Switch id="imp-fast" v-model="fast" :disabled="!ffmpeg" :label="mt('ch.fast')" />
      </div>
      </template>
      <!-- 回放（用户 2026-12-09）：新频道的回放方式；行里写了 replay= 的按行里的；直连频道不能网关录制 -->
      <div class="fld">
        <label>{{ mt('rp.imp_label') }}</label>
        <Seg v-model="replay" size="sm" :options="[{ value: '', label: mt('rp.mode_off') },
          { value: 'record', label: mt('rp.mode_record'), disabled: direct }, { value: 'operator', label: mt('rp.mode_operator') }]" @change="preview = null" />
      </div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('imp.no_hint') }}</span></div>
      <template v-if="preview">
        <div><b>{{ mt('imp.summary', { new: preview.new, dup: preview.dup, failed: preview.failed }) }}</b></div>
        <div class="tbl-wrap capped">
          <table class="tbl">
            <thead><tr><th class="mono">{{ mt('ch.no') }}</th><th>{{ mt('ch.name') }}</th><th class="hide-sm">{{ mt('ch.group') }}</th><th>{{ mt('ch.source') }}</th><th>{{ mt('ch.state') }}</th></tr></thead>
            <tbody>
              <tr v-for="it in preview.items.slice(0, 200)" :key="it.line">
                <td class="mono">{{ it.no || '-' }}</td><td>{{ it.name }}</td><td class="hide-sm">{{ it.group || '-' }}</td>
                <td class="mono imp-src">{{ it.sources.map((s) => s.url).join(' ') }}</td>
                <td>
                  <span v-if="it.error" class="danger-t">{{ errText(it.error) }}</span>
                  <Badge v-else-if="it.dup" kind="line">{{ mt('imp.dup') }}</Badge>
                  <Badge v-else kind="ok">{{ mt('imp.new') }}</Badge>
                  <Badge v-if="!it.error && it.direct" kind="line">{{ mt('state.direct') }}</Badge>
                  <Badge v-if="!it.error && it.replay" kind="line">{{ mt('rp.badge_' + it.replay) }}</Badge>
                  <div v-if="!it.error && it.dropped" class="hint">{{ mt('imp.dropped', { n: it.dropped }) }}</div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Note v-if="preview.errors.length" kind="bad">
          <div v-for="(e, i) in preview.errors.slice(0, 20)" :key="i">{{ mt('text.line', { n: e.line }) }}{{ errText(e) }}</div>
        </Note>
      </template>
      <Note v-if="error" kind="bad">{{ error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button type="button" class="btn" :class="{ busy: busy && !preview }" :disabled="busy" @click="doPreview">{{ mt('imp.preview') }}</button>
      <button type="button" class="btn pri" :class="{ busy: busy && preview }" :disabled="busy || !preview || !preview.new" @click="doImport">{{ mt('imp.do', { n: preview?.new || 0 }) }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { ref, watch } from 'vue'
import { Badge, Drawer, Icon, Note, Seg, Switch, errText, moduleApi, moduleT, parseCSV, t, toast } from '@zq/sdk'

const props = defineProps({ open: Boolean, uplinkDevs: Array, wans: { type: Array, default: () => [] }, ffmpeg: Boolean })
const emit = defineEmits(['close', 'saved'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const from = ref('paste')
const text = ref('')
const url = ref('')
const fileName = ref('')
const bind = ref('')
const bindUnicast = ref('')
const run = ref('always')
const fast = ref(true)
const direct = ref(false)
const replay = ref('')
watch(direct, (d) => { if (d && replay.value === 'record') replay.value = '' })
const preview = ref(null)
const busy = ref(false)
const error = ref('')

watch(() => props.open, (o) => {
  if (!o) return
  from.value = 'paste'
  text.value = url.value = fileName.value = error.value = ''
  bind.value = props.uplinkDevs.length ? 'if:' + props.uplinkDevs[0] : '' // 组播源默认绑定第一个上联
  bindUnicast.value = '' // 单播源默认按路由
  run.value = 'always' // 默认常驻（持续输出、换台即时），和新建频道一致
  fast.value = true
  direct.value = false
  replay.value = ''
  preview.value = null
})
function readFile(e) {
  const file = e.target.files[0]
  if (!file) return
  if (file.size > 200 * 1024) { error.value = mt('imp.too_large'); return }
  const reader = new FileReader()
  reader.onload = () => { text.value = reader.result; fileName.value = file.name; preview.value = null }
  reader.readAsText(file)
}
// 频道管理导出的 CSV（表头是频道列表的列名）：转成 TXT 频道表（带频道号、分组、主备源、处理方式、运行方式、组播、显示在频道列表）再预览导入；
// 不是这种 CSV 时返回 null，原样提交
function csvToTxt(raw) {
  const rows = parseCSV(raw)
  if (rows.length < 2) return null
  const h = rows[0].map((x) => String(x).trim())
  const col = (k) => h.indexOf(mt(k))
  const iName = col('ch.name'), iSrc = col('ch.source')
  if (iName < 0 || iSrc < 0) return null
  const iNo = col('ch.no_short'), iGroup = col('ch.group'), iMode = col('ch.mode'), iRun = col('ch.run'), iMc = col('mc.title'), iList = col('ch.listed')
  const v = (r, i) => (i >= 0 ? String(r[i] ?? '').trim() : '')
  const modes = { [mt('ch.fast')]: 'fast', [mt('ch.remux')]: 'remux' }
  const runs = { [mt('run.always')]: 'always', [mt('run.ondemand')]: 'ondemand' }
  const soft = mt('video.soft')
  const groups = new Map() // 分组 → 行；没有分组的放最前
  groups.set('', [])
  for (const r of rows.slice(1)) {
    const name = v(r, iName).replace(/,/g, ' ')
    const urls = v(r, iSrc).split(/\s+/).filter(Boolean)
    if (!name || !urls.length) continue
    const ext = []
    const no = parseInt(v(r, iNo), 10)
    if (no > 0) ext.push('no=' + no)
    const m = v(r, iMode)
    if (modes[m]) ext.push('mode=' + modes[m])
    else if (m.startsWith(soft)) {
      ext.push('mode=transcode')
      const preset = m.slice(soft.length).trim()
      if (preset) ext.push('preset=' + preset)
    }
    if (runs[v(r, iRun)]) ext.push('run=' + runs[v(r, iRun)])
    if (iMc >= 0) ext.push('mc=' + (v(r, iMc) && v(r, iMc) !== '—' ? 1 : 0))
    if (iList >= 0 && v(r, iList)) ext.push('list=' + (v(r, iList) === mt('ch.off') ? 0 : 1))
    const g = v(r, iGroup) === '—' ? '' : v(r, iGroup).replace(/,/g, ' ')
    if (!groups.has(g)) groups.set(g, [])
    groups.get(g).push([name, urls.join('#'), ...ext].join(','))
  }
  const out = []
  for (const [g, lines] of groups) {
    if (!lines.length) continue
    if (g) out.push(g + ',#genre#')
    out.push(...lines)
  }
  return out.length ? out.join('\n') : null
}
const body = () => ({ text: from.value === 'url' ? '' : csvToTxt(text.value) ?? text.value, url: from.value === 'url' ? url.value : '', bind: bind.value, bind_unicast: bindUnicast.value, run: run.value, fast: fast.value, direct: direct.value, replay: replay.value })
async function doPreview() {
  error.value = ''
  busy.value = true
  try { preview.value = await api.post('/channels/import/preview', body()) } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
async function doImport() {
  busy.value = true
  try {
    const r = await api.post('/channels/import', body())
    toast(mt('imp.done', { n: r.new }))
    emit('saved')
    emit('close')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>

<style scoped>
.imp-src { white-space: normal; overflow-wrap: anywhere; }
</style>
