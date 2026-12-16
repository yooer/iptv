<template>
  <!-- 软件转码组件（服务设置 → 运行与资源）：用户选择安装第三方的带 libx264 的完整版 ffmpeg，装上后“软件转码”可用。
       在线安装（默认国内镜像，固定版本核对 SHA-256）、自定义地址、上传文件、卸载；安装在后台进行，显示进度 -->
  <Card :title="mt('ffi.title')" :sub="mt('ffi.sub')" icon="cpu" flush collapsible collapse-key="iptv.set.ffi">
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <b>{{ mt('ffi.state') }}</b>
          <div v-if="d.installed" class="help ffi-meta">
            <span>{{ mt('ffi.source', { source: sourceText(d.installed.source) }) }}</span>
            <span class="mono">SHA-256 {{ d.installed.sha256 }}</span>
          </div>
        </div>
        <div class="ctl">
          <StatusDot v-if="d.installed" level="ok">{{ mt('ffi.installed', { version: d.installed.version || '?' }) }}</StatusDot>
          <StatusDot v-else level="off">{{ mt('ffi.not_installed') }}</StatusDot>
          <ConfirmButton v-if="d.installed" btn-class="btn sm" :message="mt('ffi.remove_confirm')" :action="remove">{{ mt('ffi.remove') }}</ConfirmButton>
        </div>
      </div>

      <!-- 安装：默认来源一键安装；也可以用自定义地址或上传 -->
      <div class="srow top">
        <div class="sl">
          <b>{{ d.installed ? mt('ffi.reinstall') : mt('ffi.install') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ffi.default_hint', { name: d.default.name }) }}</span></div>
        </div>
        <div class="ctl">
          <button type="button" class="btn pri" :class="{ busy: busy && mode === 'default' }" :disabled="busy" @click="install('', '')">
            <Icon name="download" :size="15" />{{ mt('ffi.install_default') }}
          </button>
          <button type="button" class="btn ghost" @click="custom = !custom">{{ custom ? mt('ffi.hide_custom') : mt('ffi.show_custom') }}</button>
        </div>
      </div>
      <div v-if="custom" class="srow top">
        <div class="sl">
          <b>{{ mt('ffi.custom') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ffi.custom_hint') }}</span></div>
        </div>
        <div class="ctl ffi-custom">
          <input v-model.trim="url" class="inp mono" :placeholder="mt('ffi.url_ph')" :aria-label="mt('ffi.url')" />
          <input v-model.trim="sha" class="inp mono" :placeholder="mt('ffi.sha_ph')" :aria-label="mt('ffi.sha')" />
          <div class="inl">
            <button type="button" class="btn" :disabled="busy || !url" @click="install(url, sha)">{{ mt('ffi.install_url') }}</button>
            <label class="btn" :class="{ disabled: busy }">
              <Icon name="upload" :size="15" />{{ mt('ffi.upload') }}
              <input type="file" class="ffi-file" :disabled="busy" @change="upload" />
            </label>
          </div>
        </div>
      </div>
    </div>
    <div class="ffi-notes">
      <Note v-if="running" kind="info">{{ progressText }}</Note>
      <Note v-else-if="d.job.state === 'failed' && d.job.error" kind="bad">{{ mt('ffi.failed') }}{{ errText(d.job.error) }}</Note>
      <Note v-else-if="d.job.state === 'done'" kind="ok">{{ mt('ffi.done') }}</Note>
      <Note v-if="error" kind="bad">{{ error }}</Note>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ffi.gpl') }}</span></div>
      <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ffi.cpu') }}</span></div>
    </div>
  </Card>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { Card, ConfirmButton, Icon, Note, StatusDot, bytes, errText, moduleApi, moduleT, toast, upload as uploadFile } from '@zq/sdk'

const emit = defineEmits(['changed'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const d = reactive({ installed: null, job: { state: 'idle' }, default: { name: '' }, caps: {} })
const custom = ref(false)
const url = ref('')
const sha = ref('')
const mode = ref('')
const error = ref('')
const uploading = ref(false)
const running = computed(() => ['downloading', 'checking'].includes(d.job.state))
const busy = computed(() => running.value || uploading.value)
const progressText = computed(() => {
  const j = d.job
  if (j.state === 'checking') return mt('ffi.checking')
  return j.total ? mt('ffi.downloading_of', { got: bytes(j.got), total: bytes(j.total), pct: Math.floor((j.got / j.total) * 100) })
    : mt('ffi.downloading', { got: bytes(j.got || 0) })
})
const sourceText = (s) => (s?.startsWith('upload:') ? mt('ffi.uploaded', { name: s.slice(7) }) : s)

// 安装进行中每秒取一次进度
let timer = null
let wasRunning = false
async function load() {
  clearTimeout(timer)
  try {
    Object.assign(d, await api.get('/ffmpeg'))
  } catch (e) { error.value = errText(e) }
  if (wasRunning && !running.value && d.job.state === 'done') emit('changed') // 装好了：“软件转码”可用了
  wasRunning = running.value
  if (running.value) timer = setTimeout(load, 1000)
}
onMounted(load)
onBeforeUnmount(() => clearTimeout(timer))

async function install(u, s) {
  error.value = ''
  mode.value = u ? 'url' : 'default'
  try {
    await api.post('/ffmpeg/install', { url: u, sha256: s })
    wasRunning = true
    await load()
  } catch (e) { error.value = errText(e) }
}
async function upload(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  error.value = ''
  uploading.value = true
  const q = new URLSearchParams({ name: file.name })
  if (sha.value) q.set('sha256', sha.value)
  try {
    await uploadFile(`/m/iptv/ffmpeg/upload?${q}`, file)
    toast(mt('ffi.done'))
    emit('changed')
  } catch (err) { error.value = errText(err) } finally {
    uploading.value = false
    load()
  }
}
async function remove() {
  await api.del('/ffmpeg')
  toast(mt('ffi.removed'))
  emit('changed')
  load()
}
</script>

<style scoped>
.ffi-meta { flex-direction: column; align-items: flex-start; gap: 2px; overflow-wrap: anywhere; }
.ffi-custom { flex: 1 1 360px; flex-direction: column; align-items: stretch; }
.ffi-file { display: none; }
.ffi-notes { padding: 0 18px 14px; display: flex; flex-direction: column; gap: 8px; }
</style>
