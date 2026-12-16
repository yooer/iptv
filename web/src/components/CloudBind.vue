<template>
  <!-- 云平台绑定入口（顶栏云平台弹层、授权管理页共用），已绑定时不显示。
       手机扫码绑定：管理员打开时向云平台申请一次性口令（POST /api/system/license/bind-token，10 分钟有效），
       二维码内容是带口令的云平台地址；手机扫码后在云平台登录并确认绑定。口令到期前自动换新的。
       另一种方式（在本机填写云平台账号的 20 位绑定码）的表单在授权管理页，弹层里给一个入口按钮。
       只有管理员能绑定；lic 为 GET /api/system/license 的结果。绑定成功后触发 bound 事件。 -->
  <div v-if="!lic.bound" class="zq-bind" :class="{ page }">
    <template v-if="qr">
      <img :src="qr" :alt="$t('cloud.scan_bind')" width="128" height="128" />
      <div class="zq-bind-tx">
        <b v-if="page">{{ $t('cloud.scan_bind') }}</b>
        <span class="zq-bind-l1">{{ $t('cloud.qr_hint3') }}</span>
        <small>{{ $t('cloud.qr_hint_ttl') }}</small>
      </div>
    </template>
    <div v-else-if="!page" class="zq-bind-none">
      <Icon name="qr" :size="20" />
      <span>{{ !isAdmin ? $t('cloud.ask_admin2') : failed ? $t('cloud.qr_failed') : $t('cloud.no_qr') }}</span>
    </div>
    <router-link v-if="!page && isAdmin" to="/system/license" class="btn sm"><Icon name="key" :size="14" />{{ $t('cloud.use_code') }}</router-link>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import qrcode from 'qrcode-generator'
import Icon from './Icon.vue'
import { post } from '../api'
import { hasRole } from '../session'

const props = defineProps({ lic: { type: Object, required: true }, page: Boolean })
const emit = defineEmits(['bound'])
const isAdmin = computed(() => hasRole('admin'))

const url = ref('')
const failed = ref(false)
let timer = 0
let stopped = false

// 申请口令；到期前 1 分钟换新的。申请失败（云平台连不上等）1 分钟后再试。
async function refresh() {
  clearTimeout(timer)
  if (stopped || !isAdmin.value || props.lic.bound || props.lic.server === false) return
  let wait = 60
  try {
    const r = await post('/system/license/bind-token')
    failed.value = false
    if (r.bound) {
      url.value = ''
      emit('bound')
      return
    }
    url.value = r.url || ''
    wait = Math.max(30, (r.expires || 0) - Math.floor(Date.now() / 1000) - 60)
  } catch {
    url.value = ''
    failed.value = true
  }
  if (!stopped) timer = setTimeout(refresh, wait * 1000)
}

onMounted(refresh)
onBeforeUnmount(() => { stopped = true; clearTimeout(timer) })
// 绑定状态变了（比如刚在别处绑定或被移除）：重新判断要不要显示二维码
watch(() => props.lic.bound, (b) => { if (b) { url.value = ''; clearTimeout(timer) } else refresh() })

// 二维码内容是完整的绑定网址；用 qrcode-generator 生成 GIF data URL
const qr = computed(() => {
  if (!url.value) return ''
  try {
    const q = qrcode(0, 'M')
    q.addData(url.value)
    q.make()
    return q.createDataURL(4, 2)
  } catch { return '' }
})
</script>
