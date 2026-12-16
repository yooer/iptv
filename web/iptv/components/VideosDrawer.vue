<template>
  <!-- 视频文件：上传（TS 原样保存，MP4 转成 TS）、改名、删除；频道节目源选“视频文件”时从这里选用（pick 为真时每行有“选用”）。
       文件放在数据盘，没有数据盘时说明原因。不转码：编码要是机顶盒能放的 -->
  <Drawer :open="open" icon="player-play" :title="mt('vid.title')" :sub="mt('vid.hint')" @close="emit('close')">
    <div class="form">
      <Note v-if="loaded && !space.disk" kind="warn">{{ mt('vid.no_disk') }}</Note>
      <template v-else>
        <div class="inl vd-top">
          <label class="btn pri" :class="{ disabled: uploading }">
            <Icon name="upload" :size="15" />{{ mt('vid.upload') }}
            <input type="file" class="vd-file" accept=".ts,.mp4,.m4v,video/mp2t,video/mp4" :disabled="uploading" @change="pickFile" />
          </label>
          <span class="faint vd-space">{{ mt('vid.space', { used: bytes(space.used), free: bytes(space.free) }) }}</span>
        </div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('vid.formats') }}</span></div>
        <div v-if="uploading" class="vd-prog">
          <span class="trunc">{{ upName }}</span>
          <Meter :value="upPct" :warn="101" :fault="101">{{ upPct < 100 ? upPct + '%' : mt('vid.checking') }}</Meter>
        </div>
      </template>
      <Note v-if="error" kind="bad">{{ error }}</Note>

      <Empty v-if="loaded && space.disk && !items.length" icon="player-play" small :title="mt('vid.empty')" />
      <div v-for="v in items" :key="v.id" class="vd-row">
        <div v-if="editing === v.id" class="inl grow">
          <input v-model.trim="newName" class="inp grow" maxlength="64" :aria-label="mt('vid.rename')" @keyup.enter="rename(v)" />
          <button type="button" class="btn sm ghost" :disabled="!newName || busy" @click="rename(v)"><Icon name="check" :size="14" />{{ mt('grp.save') }}</button>
          <button type="button" class="btn sm ghost" @click="editing = ''"><Icon name="x" :size="14" />{{ mt('grp.cancel') }}</button>
        </div>
        <template v-else>
          <div class="vd-main">
            <b class="trunc">{{ v.name }}</b>
            <span class="faint vd-meta">{{ meta(v) }}</span>
            <span v-if="v.channels.length" class="faint vd-meta">{{ mt('vid.used_by', { names: v.channels.join('、') }) }}</span>
          </div>
          <button v-if="make && !pick" type="button" class="btn sm" @click="emit('make', v)"><Icon name="plus" :size="14" />{{ mt('vid.make') }}</button>
          <button v-if="pick" type="button" class="btn sm" :class="{ pri: v.id === current }" @click="emit('pick', v)">{{ v.id === current ? mt('vid.picked') : mt('vid.pick') }}</button>
          <button type="button" class="btn sm ghost" @click="startEdit(v)"><Icon name="edit" :size="14" />{{ mt('vid.rename') }}</button>
          <ConfirmButton btn-class="btn sm ghost danger" :message="mt('vid.delete_confirm', { name: v.name })" :action="() => remove(v)">
            <Icon name="trash" :size="14" />{{ t('common.delete') }}
          </ConfirmButton>
        </template>
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ mt('grp.close') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { ref, watch } from 'vue'
import { ConfirmButton, Drawer, Empty, Icon, Meter, Note, bytes, durationText, errText, moduleApi, moduleT, session, t, toast } from '@zq/sdk'

// pick：选用模式（频道编辑里打开），current 为当前选中的视频 ID；make：每行有“做成频道”（频道编辑没开着时）
const props = defineProps({ open: Boolean, pick: Boolean, make: Boolean, current: { type: String, default: '' } })
const emit = defineEmits(['close', 'pick', 'changed', 'make'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const items = ref([])
const space = ref({ disk: true, used: 0, free: 0 })
const loaded = ref(false)
const error = ref('')
const busy = ref(false)
const editing = ref('')
const newName = ref('')
const uploading = ref(false)
const upName = ref('')
const upPct = ref(0)

async function load() {
  const r = await api.get('/videos')
  items.value = r.items
  space.value = r.space
  loaded.value = true
}
watch(() => props.open, (o) => { if (o) { error.value = ''; editing.value = ''; load().catch((e) => { error.value = errText(e) }) } })

const codec = { h264: 'H.264', hevc: 'H.265', mpeg2: 'MPEG-2', mpeg1: 'MPEG-1', aac: 'AAC', aac_latm: 'AAC', mpeg: 'MP2', ac3: 'AC-3', eac3: 'E-AC-3' }
function meta(v) {
  const parts = [durationText(Math.round(v.duration))]
  if (v.width) parts.push(`${v.width}×${v.height}`)
  if (v.video) parts.push(codec[v.video] || v.video)
  if (v.audio) parts.push(codec[v.audio] || mt('vid.audio_other'))
  parts.push(bytes(v.size))
  if (v.format === 'mp4') parts.push(mt('vid.from_mp4'))
  return parts.join(' · ')
}

// 上传：大文件要看进度，用 XMLHttpRequest（基座的 upload 没有进度）；上传完服务器还要转换、检查，进度条显示“检查中”
function send(file) {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('POST', '/api/m/iptv/videos?' + new URLSearchParams({ name: file.name }))
    x.setRequestHeader('X-CSRF-Token', session.csrf || '')
    x.upload.onprogress = (e) => { if (e.lengthComputable) upPct.value = Math.floor((e.loaded / e.total) * 100) }
    x.onload = () => {
      let d = null
      try { d = JSON.parse(x.responseText) } catch { /* 非 JSON */ }
      if (x.status >= 200 && x.status < 300) resolve(d)
      else reject(Object.assign(new Error(d?.error || t('errors.common.http', { status: x.status })), { code: d?.code, params: d?.params }))
    }
    x.onerror = () => reject(Object.assign(new Error(t('errors.common.network')), { code: 'common.network' }))
    x.send(file)
  })
}
async function pickFile(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  error.value = ''
  uploading.value = true
  upName.value = file.name
  upPct.value = 0
  try {
    const v = await send(file)
    toast(mt('vid.uploaded', { name: v.name }))
    await load()
    emit('changed')
    if (props.pick) emit('pick', v) // 从频道编辑里上传的：直接选用
  } catch (err) { error.value = errText(err) } finally { uploading.value = false }
}

async function run(f, msg) {
  busy.value = true
  error.value = ''
  try {
    await f()
    if (msg) toast(msg)
    await load()
    emit('changed')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
function startEdit(v) { editing.value = v.id; newName.value = v.name }
const rename = (v) => newName.value && run(async () => { await api.put('/videos/' + v.id, { name: newName.value }); editing.value = '' })
const remove = (v) => run(() => api.del('/videos/' + v.id), mt('vid.deleted', { name: v.name }))
</script>

<style scoped>
.vd-top { align-items: center; }
.vd-file { display: none; }
.vd-space { margin-left: auto; }
.vd-prog { display: flex; flex-direction: column; gap: 6px; }
.vd-row { display: flex; align-items: center; gap: 8px; padding: 10px 0; border-top: 1px solid var(--line); min-width: 0; }
.vd-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.vd-meta { font-size: var(--fs-12); overflow-wrap: anywhere; }
</style>
