<template>
  <!-- 预览播放：播网关输出的这一路（经管理接口走 HTTPS，音频转成 AAC，浏览器才能播运营商常见的 MP2 / AC-3）。
       支持 MSE 的浏览器直接播连续的 TS 流（mpegts.js，和 VLC 一样从关键帧缓存开始，起播快），不支持的退回 HLS。
       挂载时开始，卸载时停止。浏览器只能解 H.264：H.265、MPEG-2 的频道给出播放地址，用播放器打开 -->
  <div>
    <Note v-if="unsupported" kind="warn">
      {{ mt('play.unsupported', { codec: codecLabel }) }}
      <div class="inl pp-url"><span class="mono">{{ tsUrl }}</span><CopyButton :text="tsUrl" /></div>
    </Note>
    <video v-show="!unsupported" ref="videoEl" class="pp-video" controls autoplay muted playsinline />
    <Note v-if="error" kind="bad">{{ error }}</Note>
    <div v-else-if="reconnecting" class="hint">{{ mt('play.reconnecting') }}</div>
    <div v-else-if="loading && !unsupported" class="hint">{{ mt('play.loading') }}</div>
    <div v-if="!unsupported && modeText" class="hint">{{ modeText }}</div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CopyButton, Note, errText, moduleT } from '@zq/sdk'
import { playUrls } from '../common.js'

const props = defineProps({ channel: Object, port: Number }) // channel: { id, video_codec }
const mt = moduleT('iptv')
const codecLabels = { hevc: 'H.265', mpeg2: 'MPEG-2' }
// 跟着频道状态更新：待机的按需频道打开预览时还不知道编码，启动后才发现是 H.265 / MPEG-2
const codecLabel = computed(() => codecLabels[props.channel.video_codec] || '')
const unsupported = computed(() => !!codecLabel.value)
const tsUrl = playUrls(props.channel.id, props.port || 5678).ts
// 播放方式说明：主音频是 AAC 时原样播放（和机顶盒收到的同一路），否则音频经 ffmpeg 转成 AAC（画面不变）
const audioLabels = { mpeg: 'MP2', ac3: 'AC-3', eac3: 'E-AC-3', aac_latm: 'AAC-LATM' }
// 跟着频道状态更新：按需频道是预览时才启动的，刚打开时还不知道音频编码
const modeText = computed(() => {
  const ac = props.channel.audio_codec
  return ac === 'aac' ? mt('play.direct') : audioLabels[ac] ? mt('play.transcoded', { codec: audioLabels[ac] }) : ''
})
const videoEl = ref(null)
const loading = ref(true)
const reconnecting = ref(false)
const error = ref('')
let hls = null
let ts = null // mpegts.js 播放器
let stall = null
const base = `/api/m/iptv/channels/${props.channel.id}/preview/`
// 播放库开始播放时才加载（单独的文件，不打进每个 IPTV 页面）
let mpegts = null
let Hls = null
let useTs = false
let gone = false // 加载播放库期间组件已经卸载
let retries = 0

onMounted(async () => {
  if (unsupported.value) return
  try {
    mpegts = (await import('../vendor/mpegts.mjs')).default
    useTs = mpegts.isSupported() && mpegts.getFeatureList().mseLivePlayback
    // mpegts.js 默认往控制台打很多调试信息：只留错误
    Object.assign(mpegts.LoggingControl, { enableVerbose: false, enableDebug: false, enableInfo: false, enableWarn: false })
    if (!useTs) Hls = (await import('../vendor/hls.light.mjs')).default
  } catch {
    error.value = mt('play.failed')
    loading.value = false
    return
  }
  if (gone) return
  const src = base + 'index.m3u8'
  const video = videoEl.value
  video.addEventListener('playing', () => { loading.value = false }, { once: true })
  if (useTs) attachTs(video)
  else if (Hls?.isSupported()) attach(src, video)
  else if (video.canPlayType('application/vnd.apple.mpegurl')) video.src = src // Safari 原生支持 HLS
  else { error.value = mt('play.no_mse'); loading.value = false }
  // 卡住检测：正在播放但画面 12 秒没往前走，重新连接（最多 5 次）；还没开始播时不算（服务器最多等 25 秒出第一个分片）
  let lastT = -1, still = 0
  stall = setInterval(() => {
    if (loading.value || error.value || !videoEl.value) return
    const t = videoEl.value.currentTime
    still = t === lastT && !videoEl.value.paused ? still + 1 : 0
    lastT = t
    if (still >= 3) { still = 0; reconnect(src) }
  }, 4000)
})
function stopPlayer() {
  clearInterval(stall)
  close()
  const v = videoEl.value
  if (v) { v.pause(); v.removeAttribute('src'); v.load() }
}
onBeforeUnmount(() => {
  gone = true
  stopPlayer()
})
// 播着播着发现浏览器解不了的编码：停掉播放器，改成提示用播放器打开（不再报“播放失败，请检查节目源”）
watch(unsupported, (u) => {
  if (!u) return
  stopPlayer()
  error.value = ''
  loading.value = false
  reconnecting.value = false
})

// 连续 TS 流：关掉预读缓冲、追直播延迟，收到就播。流断了（预览停止、频道重启）或出错就重连；
// 接口拒绝（4xx，如预览数量已达上限、频道未开启）时取一次错误原因提示，不重试
function attachTs(video) {
  const player = mpegts.createPlayer({ type: 'mpegts', isLive: true, url: base + 'live.ts' }, {
    enableWorker: false, // 基座的 CSP 不允许 blob 线程
    enableStashBuffer: false, lazyLoad: false, autoCleanupSourceBuffer: true,
    liveBufferLatencyChasing: true, liveBufferLatencyMaxLatency: 3, liveBufferLatencyMinRemain: 0.5,
  })
  ts = player
  const mine = () => ts === player // 已经换掉或销毁的播放器，它后来的事件不再处理
  player.on(mpegts.Events.MEDIA_INFO, () => { if (mine()) { retries = 0; reconnecting.value = false } })
  player.on(mpegts.Events.LOADING_COMPLETE, () => { if (mine()) reconnect() })
  player.on(mpegts.Events.ERROR, async (type, _detail, info) => {
    if (!mine()) return
    if (type === mpegts.ErrorTypes.NETWORK_ERROR && info?.code >= 400 && info.code < 500) {
      let msg = mt('play.failed')
      try { msg = errText(await (await fetch(base + 'live.ts')).json()) } catch { /* 用默认文字 */ }
      if (mine()) fail(msg)
      return
    }
    reconnect()
  })
  player.attachMediaElement(video)
  player.load()
  player.play()?.catch(() => { /* 静音自动播放被拦时由用户点播放 */ })
}

// HLS：出错时自动恢复：网络错误重新加载、解码错误先 recoverMediaError；恢复不了就整体重连，重连 5 次后才提示失败
function attach(src, video) {
  hls = new Hls({ liveSyncDurationCount: 1, manifestLoadingTimeOut: 30000, manifestLoadingMaxRetry: 2, fragLoadingMaxRetry: 4, enableWorker: false }) // 基座的 CSP 不允许 blob 线程
  hls.on(Hls.Events.FRAG_BUFFERED, () => { retries = 0; reconnecting.value = false })
  hls.on(Hls.Events.ERROR, (_, d) => {
    if (!d.fatal) return
    // 播放列表请求被接口拒绝（如预览数量已达上限、频道未开启）：直接提示原因，不重试
    if (d.response?.code >= 400 && d.response.code < 500 && d.networkDetails?.responseText) {
      let msg = mt('play.failed')
      try { msg = errText(JSON.parse(d.networkDetails.responseText)) } catch { /* 用默认文字 */ }
      fail(msg)
      return
    }
    if (d.type === Hls.ErrorTypes.MEDIA_ERROR && retries === 0) { retries++; hls.recoverMediaError(); return }
    reconnect(src)
  })
  hls.loadSource(src)
  hls.attachMedia(video)
}
function reconnect(src = base + 'index.m3u8') {
  if (unsupported.value || gone) return // 已改成“用播放器打开”的提示，或组件已卸载
  if (++retries > 5) { fail(mt('play.failed')); return }
  reconnecting.value = true
  close()
  if (!videoEl.value) return
  if (useTs) attachTs(videoEl.value)
  else attach(src, videoEl.value)
}
function fail(msg) {
  if (unsupported.value) return
  error.value = msg
  loading.value = false
  reconnecting.value = false
  close()
}
function close() {
  if (hls) { hls.destroy(); hls = null }
  if (ts) {
    const p = ts
    ts = null
    try { p.pause(); p.unload(); p.detachMediaElement(); p.destroy() } catch { /* 已经销毁 */ }
  }
}
</script>

<style scoped>
.pp-video { display: block; width: 100%; border-radius: var(--r-md); background: var(--surface-3); }
.pp-url { margin-top: 6px; overflow-wrap: anywhere; }
</style>
