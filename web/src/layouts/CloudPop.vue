<template>
  <!-- 顶栏“云平台”：设备名称与绑定状态、机器码（在线离线都显示）、云平台连接状态；未绑定时显示扫码绑定和“填写绑定码”入口。
       授权信息只在模块相关页面显示，这里不显示授权细节。解绑只能在云平台上做，这里没有解绑入口。 -->
  <TopPop id="cloud" icon="cloud" :label="btnLabel" :title="$t('cloud.title')" :dot="conn === 'ok' ? 'ok' : conn === 'bad' ? 'bad' : 'off'" pop-class="zq-cl" @open="load">
    <div class="zq-tp-h">
      <b>{{ $t('cloud.title') }}</b>
      <StatusDot :level="connLevel">{{ $t('cloud.conn_' + conn) }}</StatusDot>
    </div>
    <div class="zq-cl-st">
      <span class="zq-cl-ic" :class="conn === 'bad' ? 'bad' : bound ? 'ok' : ''"><Icon :name="cloudIcon" :size="22" /></span>
      <div class="zq-cl-name">
        <div class="zq-cl-nl"><b class="trunc">{{ bound ? lic.device_name || $t('app.name') : $t('app.name') }}</b><Badge :kind="bound ? 'ok' : ''">{{ bound ? $t('cloud.bound') : $t('cloud.unbound') }}</Badge></div>
        <small>{{ conn === 'off' ? $t('cloud.sub_off') : conn === 'bad' ? $t('cloud.sub_bad2') : bound ? $t('cloud.sub_bound') : $t('cloud.sub_unbound2') }}</small>
      </div>
    </div>
    <dl class="zq-cl-grid">
      <dt>{{ $t('dashboard.machine_code') }}</dt>
      <dd class="zq-cl-mc">
        <span ref="mcEl" class="mono">{{ lic.machine_code || '-' }}</span>
        <button v-if="lic.machine_code" type="button" class="btn sm zq-cl-copy" :class="{ done: copied }" aria-live="polite" @click="copy">{{ copied ? $t('cloud.copied') : $t('common.copy') }}</button>
      </dd>
      <dt>{{ $t('cloud.conn') }}</dt>
      <dd><StatusDot :level="connLevel">{{ $t('cloud.conn_' + conn) }}</StatusDot></dd>
      <dt>{{ $t('cloud.bind_state') }}</dt>
      <dd><StatusDot :level="bound ? 'ok' : 'off'">{{ bound ? $t('cloud.bound') : $t('cloud.unbound') }}</StatusDot></dd>
      <template v-if="bound">
        <dt>{{ $t('cloud.device_name') }}</dt>
        <dd class="trunc" :title="lic.device_name">{{ lic.device_name || '-' }}</dd>
      </template>
    </dl>
    <!-- 未绑定：扫码绑定（方式一的快捷入口）；或在本机填写绑定码（方式二，在授权管理页） -->
    <CloudBind :lic="lic" class="zq-cl-bind" />
    <div class="zq-tp-f">
      <button type="button" class="btn sm" :disabled="busy" @click="refresh"><Icon name="refresh" :size="14" />{{ $t('cloud.refresh') }}</button>
      <router-link to="/system/license" class="zq-tp-link">{{ bound ? $t('cloud.to_cloud_page') : $t('cloud.to_bind') }}</router-link>
    </div>
  </TopPop>
</template>

<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { usePoll } from '../poll'
import TopPop from './TopPop.vue'
import Badge from '../components/Badge.vue'
import CloudBind from '../components/CloudBind.vue'
import Icon from '../components/Icon.vue'
import StatusDot from '../components/StatusDot.vue'
import { get } from '../api'
import { siteName } from '../sitename'
import { t } from '../i18n'
import { toast } from '../toast'

const lic = ref({})
const busy = ref(false)
const copied = ref(false)
const mcEl = ref(null)
let copyTimer

async function load() {
  try { lic.value = await get('/system/license') } catch { /* 保持原值 */ }
  // 浏览器标签页标题用的设备名称（绑定了云平台时是云平台上的设备名称），复用这里的轮询，不另发请求
  siteName.value = (lic.value.bound && lic.value.device_name) || ''
}
async function refresh() {
  busy.value = true
  await load()
  busy.value = false
  toast(t('cloud.refreshed'))
}
usePoll(load, 300000) // 统一轮询：页面隐藏时暂停
onBeforeUnmount(() => clearTimeout(copyTimer))

// 绑定状态：断网时为最后一次从云平台拿到的
const bound = computed(() => lic.value.bound === true)
// 与云平台的连接：没连过云平台（没激活授权、也没绑定过）为“未接入”；最近一次通信失败为“未连接”；否则“已连接”
const conn = computed(() => {
  const l = lic.value
  if (typeof l.connected === 'boolean') return l.connected ? 'ok' : 'bad'
  if (!l.activated) return 'unknown'
  return l.last_error && l.last_try >= (l.last_renew || 0) ? 'bad' : 'ok'
})
const connLevel = computed(() => (conn.value === 'ok' ? 'ok' : conn.value === 'bad' ? 'fault' : 'off'))
const cloudIcon = computed(() => (conn.value === 'bad' ? 'cloud-off' : 'cloud'))
const btnLabel = computed(() => `${t('cloud.title')}：${t('cloud.conn_' + conn.value)}`)

async function copy() {
  const text = lic.value.machine_code
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    // 不支持剪贴板（非 HTTPS 等）：选中文字让用户自己复制
    const r = document.createRange()
    r.selectNodeContents(mcEl.value)
    const s = getSelection(); s.removeAllRanges(); s.addRange(r)
    toast(t('cloud.copy_manual'), 'warning')
    return
  }
  copied.value = true
  clearTimeout(copyTimer)
  copyTimer = setTimeout(() => (copied.value = false), 2000)
}
</script>
