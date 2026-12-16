<template>
  <!-- 台标库（服务设置 → 台标）：产品不带第三方台标，来源由用户选：
       台标地址模板（可选列表里的公开项目或自定义，只取用得到的台标）或台标包（地址、上传）。统一成 320×160 PNG，按频道名自动匹配 -->
  <Card :title="mt('ll.title')" :sub="mt('ll.sub')" icon="grid" flush collapsible collapse-key="iptv.set.logos">
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <b>{{ mt('ll.state') }}</b>
          <div class="help">
            <span v-if="d.mode === 'template'" class="mono ll-src">{{ d.template }}</span>
            <span v-else-if="d.mode === 'pack'" class="ll-src">{{ sourceText(d.source) }}</span>
          </div>
          <!-- 状态文字放在标题下（手机上能换行，不撑出横向滚动），按钮留在右边 -->
          <div class="help">
            <!-- 状态点的 .chip 不换行：长文字单独放在后面 -->
            <StatusDot :level="d.mode ? 'ok' : 'off'" />
            <span>{{ d.mode ? mt('ll.state_' + d.mode, { n: d.count, size: bytes(d.size), matched: d.matched, missing: d.missing }) : mt('ll.off') }}</span>
          </div>
        </div>
        <div class="ctl">
          <button v-if="d.mode === 'template'" type="button" class="btn sm" @click="refresh">{{ mt('ll.refresh') }}</button>
          <ConfirmButton v-if="d.mode" btn-class="btn sm" :message="mt('ll.off_confirm')" :action="turnOff">{{ mt('ll.turn_off') }}</ConfirmButton>
        </div>
      </div>

      <!-- 云平台台标包（0.6.5，决定 2026-11-18：默认关闭，酒店自己打开；生效顺序 用户台标包 > 云平台 > 模板） -->
      <div class="srow">
        <div class="sl">
          <b>{{ mt('ll.cloud') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.cloud_hint') }}</span></div>
          <div v-if="d.cloud.on" class="help">
            <StatusDot v-if="d.cloud.count" level="ok">{{ mt('ll.cloud_state', { v: d.cloud.version, n: d.cloud.count, size: bytes(d.cloud.size) }) }}</StatusDot>
            <StatusDot v-else-if="!d.cloud.checked" level="warn">{{ mt('ll.cloud_wait') }}</StatusDot>
            <span v-if="d.cloud.error" class="warn-t">{{ mt('ll.cloud_err', { e: errText({ code: d.cloud.code, message: d.cloud.error }) }) }}</span>
            <span v-else-if="d.cloud.checked" class="faint">{{ mt('ll.cloud_checked', { t: datetime(d.cloud.checked) }) }}</span>
          </div>
        </div>
        <div class="ctl">
          <button v-if="d.cloud.on" type="button" class="btn sm" @click="cloudRefresh">{{ mt('ll.cloud_refresh') }}</button>
          <ConfirmSwitch id="iptv-ll-cloud" :model-value="d.cloud.on" :label="mt('ll.cloud')" :off-message="mt('ll.cloud_off_confirm')" :action="setCloud" />
        </div>
      </div>

      <!-- Cloudflare 优选节点 -->
      <div class="srow">
        <div class="sl">
          <b>{{ mt('ll.cf') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.cf_hint') }}</span></div>
          <div class="help">
            <StatusDot v-if="d.cf && d.cf.ip" level="ok"><span class="mono">{{ d.cf.ip }}</span>（{{ mt('ll.cf_rtt', { ms: d.cf.rtt_ms }) }}）</StatusDot>
            <StatusDot v-else level="off">{{ mt('ll.cf_none') }}</StatusDot>
            <span v-if="d.cf && d.cf.updated_at" class="faint">{{ mt('ll.cf_at', { t: datetime(d.cf.updated_at) }) }}</span>
          </div>
        </div>
        <div class="ctl">
          <button type="button" class="btn sm" :disabled="busy" @click="cfRefresh">{{ mt('ll.cf_refresh') }}</button>
        </div>
      </div>

      <!-- 方式一：台标地址模板 -->
      <div class="srow top">
        <div class="sl">
          <b>{{ mt('ll.template') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.template_hint') }}</span></div>
        </div>
        <div class="ctl ll-col">
          <select v-model="preset" class="sel" :aria-label="mt('ll.template')">
            <option v-for="p in d.presets" :key="p.template" :value="p.template">{{ p.name }}</option>
            <option value="">{{ mt('ll.custom') }}</option>
          </select>
          <input v-if="!preset" v-model.trim="custom" class="inp mono" placeholder="https://example.com/logo/{name}.png" :aria-label="mt('ll.custom')" />
          <button type="button" class="btn pri" :disabled="busy || !tplValue" @click="useTemplate">{{ mt('ll.use_template') }}</button>
        </div>
      </div>

      <!-- 方式二：台标包 -->
      <div class="srow top">
        <div class="sl">
          <b>{{ mt('ll.pack') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.pack_hint') }}</span></div>
        </div>
        <div class="ctl ll-col">
          <input v-model.trim="packUrl" class="inp mono" placeholder="https://…/logos.zip" :aria-label="mt('ll.pack_url')" />
          <div class="inl">
            <button type="button" class="btn" :disabled="busy || !packUrl" @click="downloadPack">{{ mt('ll.download') }}</button>
            <label class="btn" :class="{ disabled: busy }">
              <Icon name="upload" :size="15" />{{ mt('ll.upload') }}
              <input type="file" class="ll-file" accept=".zip,.gz,.tgz,application/zip,application/gzip" :disabled="busy" @change="upload" />
            </label>
          </div>
        </div>
      </div>
    </div>
    <div class="ll-notes">
      <Note v-if="d.job.state === 'downloading'" kind="info">{{ mt('ll.downloading') }}</Note>
      <Note v-else-if="d.job.state === 'failed' && d.job.error" kind="bad">{{ mt('ll.failed') }}{{ errText(d.job.error) }}</Note>
      <Note v-if="uploading" kind="info">{{ mt('ll.installing') }}</Note>
      <Note v-if="error" kind="bad">{{ error }}</Note>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.legal') }}</span></div>
    </div>
  </Card>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { Card, ConfirmButton, ConfirmSwitch, Icon, Note, StatusDot, bytes, datetime, errText, moduleApi, moduleT, toast, upload as uploadFile } from '@zq/sdk'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const d = reactive({ mode: '', template: '', source: '', count: 0, size: 0, matched: 0, missing: 0, presets: [], job: { state: 'idle' },
  cloud: { on: false, version: '', count: 0, size: 0, checked: 0, error: '', code: '' } })
const preset = ref('')
const custom = ref('')
const packUrl = ref('')
const error = ref('')
const uploading = ref(false)
const busy = computed(() => uploading.value || d.job.state === 'downloading')
const tplValue = computed(() => preset.value || custom.value)
const sourceText = (s) => (s?.startsWith('upload:') ? mt('ll.uploaded', { name: s.slice(7) }) : s)

// 下载台标包、按模板补取时每 2 秒刷新一次
let timer = null
let first = true
async function load() {
  clearTimeout(timer)
  try {
    Object.assign(d, await api.get('/logos'))
    if (first) { // 第一次：选中当前用的模板（不在列表里时放到自定义）
      first = false
      if (d.mode === 'template') {
        if (d.presets.some((p) => p.template === d.template)) preset.value = d.template
        else { preset.value = ''; custom.value = d.template }
      } else preset.value = d.presets[0]?.template || ''
    }
  } catch (e) { error.value = errText(e) }
  const cloudBusy = d.cloud.on && !d.cloud.count && !d.cloud.checked // 刚打开、还在下载
  if (d.job.state === 'downloading' || cloudBusy) timer = setTimeout(load, 2000)
  else if (d.mode === 'template' || d.cloud.on) timer = setTimeout(load, 10000)
}
onMounted(load)
onBeforeUnmount(() => clearTimeout(timer))

async function run(f, msg) {
  error.value = ''
  try {
    await f()
    if (msg) toast(msg)
  } catch (e) { error.value = errText(e) }
  load()
}
const useTemplate = () => run(() => api.put('/logos/source', { mode: 'template', template: tplValue.value }), mt('ll.template_saved'))
const refresh = () => run(() => api.post('/logos/refresh'), mt('ll.refreshing'))
const turnOff = () => run(() => api.put('/logos/source', { mode: '', template: '' }), mt('ll.turned_off'))
async function setCloud(on) {
  error.value = ''
  try {
    await api.put('/logos/cloud', { on })
    toast(on ? mt('ll.cloud_on') : mt('ll.cloud_off'))
  } catch (e) { error.value = errText(e); throw e } finally { load() }
}
const cloudRefresh = () => run(() => api.post('/logos/cloud/refresh'), mt('ll.cloud_checking'))
const cfRefresh = () => run(() => api.post('/logos/cf/refresh'), mt('ll.cf_done'))
const downloadPack = () => run(() => api.post('/logos/pack', { url: packUrl.value }))
async function upload(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  uploading.value = true
  error.value = ''
  try {
    const r = await uploadFile('/m/iptv/logos/pack/upload?' + new URLSearchParams({ name: file.name }), file)
    toast(mt('ll.installed', { n: r.count }))
  } catch (err) { error.value = errText(err) } finally {
    uploading.value = false
    load()
  }
}
</script>

<style scoped>
.ll-col { flex: 1 1 360px; flex-direction: column; align-items: stretch; }
.ll-src { overflow-wrap: anywhere; }
.ll-file { display: none; }
.ll-notes { padding: 0 18px 14px; display: flex; flex-direction: column; gap: 8px; }
</style>
