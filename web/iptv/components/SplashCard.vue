<template>
  <!-- 播放器开机画面：打开桌趣播放器到出画面之间显示。没上传时是默认开机背景（抽象色块墙）+ 通用电视图标 +“电视”，和盒子上一样（不带任何品牌），酒店可以换成自己的 logo 或欢迎图 -->
  <Card :title="mt('sp.title')" :sub="mt('sp.sub')" icon="device-tv" flush collapsible collapse-key="iptv.set.splash">
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ mt('sp.current') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('sp.hint') }}</span></div></div>
        <div class="ctl sp-col">
          <div class="sp-preview">
            <img v-if="info.set" :src="previewUrl" :alt="mt('sp.current')" />
            <span v-else class="sp-default" role="img" :aria-label="mt('sp.default')" :title="mt('sp.default')" :style="{ backgroundImage: `url(${wall})` }"><Icon name="device-tv" :size="40" /><span>{{ mt('sp.tv') }}</span></span>
          </div>
          <div class="inl">
            <label class="btn" :class="{ disabled: busy }">
              <Icon name="upload" :size="15" />{{ info.set ? mt('sp.replace') : mt('sp.upload') }}
              <input type="file" class="sp-file" accept="image/png,image/jpeg,image/gif,image/webp" :disabled="busy" @change="upload" />
            </label>
            <ConfirmButton v-if="info.set" btn-class="btn" :message="mt('sp.reset_confirm')" :action="reset">{{ mt('sp.reset') }}</ConfirmButton>
          </div>
        </div>
      </div>
    </div>
    <Note v-if="error" kind="error">{{ error }}</Note>
  </Card>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { Card, ConfirmButton, Icon, Note, errText, moduleApi, moduleT, toast, upload as uploadFile } from '@zq/sdk'
// 默认开机背景（播放器 splash_wall.jpg 缩到 640×360），预览和盒子上看到的一样
import wall from '../assets/splash-wall.jpg'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
const info = ref({ set: false })
const busy = ref(false)
const error = ref('')
// 换图后地址带上 rev，浏览器不用旧缓存
const previewUrl = computed(() => '/api/m/iptv/player/splash?rev=' + (info.value.rev || ''))

async function load() {
  try { info.value = (await api.get('/player')).splash || { set: false } } catch (e) { error.value = errText(e) }
}
onMounted(load)

async function upload(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  busy.value = true
  error.value = ''
  try {
    await uploadFile('/m/iptv/player/splash', file)
    toast(mt('sp.saved'))
  } catch (err) { error.value = errText(err) } finally {
    busy.value = false
    load()
  }
}

async function reset() {
  error.value = ''
  try {
    await api.del('/player/splash')
    toast(mt('sp.reset_done'))
  } catch (err) { error.value = errText(err) }
  load()
}
</script>

<style scoped>
.sp-col { flex: 1 1 360px; flex-direction: column; align-items: flex-start; gap: 10px; }
.sp-file { display: none; }
.sp-preview { width: 320px; max-width: 100%; aspect-ratio: 16 / 9; background: #000; border-radius: var(--radius, 6px); display: flex; align-items: center; justify-content: center; overflow: hidden; }
.sp-preview img { max-width: 100%; max-height: 100%; }
.sp-default { width: 100%; height: 100%; color: #e8eaed; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; background-size: cover; background-position: center; }
</style>
