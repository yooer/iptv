<template>
  <!-- 首次使用引导（运行状态页）：组播上联 → 添加频道 → 把频道列表地址给机顶盒。每步标出是否完成，点按钮直接过去。
       一直显示到点过“查看地址”（最后一步）或点“不再显示”为止（记在这个浏览器里），不会加了一个频道就消失 -->
  <Card :title="mt('onboard.title')" :sub="mt('onboard.sub')" icon="info-circle" flush>
    <template #actions>
      <button type="button" class="btn sm ghost" @click="finish">{{ mt('onboard.dismiss') }}</button>
    </template>
    <div class="srows">
      <div v-for="(st, i) in steps" :key="st.key" class="srow">
        <div class="sl">
          <StatusDot :level="st.done ? 'ok' : 'off'"><b>{{ i + 1 }}. {{ mt('onboard.' + st.key) }}</b></StatusDot>
          <div class="help"><span>{{ mt('onboard.' + st.key + '_hint') }}</span></div>
        </div>
        <div class="ctl inl">
          <a v-if="st.href" :href="st.href" class="btn" :class="{ pri: !st.done && i === firstTodo }">{{ mt('onboard.' + st.key + '_go') }}</a>
          <button v-else type="button" class="btn" :class="{ pri: i === firstTodo }" @click="openPlaylist">{{ mt('onboard.' + st.key + '_go') }}</button>
        </div>
      </div>
    </div>
  </Card>
</template>

<script setup>
import { computed } from 'vue'
import { Card, StatusDot, moduleT } from '@zq/sdk'

// uplinks：已有的组播上联数；channels：频道数
const props = defineProps({ uplinks: Number, channels: Number })
const emit = defineEmits(['playlist', 'done'])
const mt = moduleT('iptv')
const steps = computed(() => [
  { key: 'uplink', done: props.uplinks > 0, href: '#/m/iptv/uplinks' },
  { key: 'channel', done: props.channels > 0, href: '#/m/iptv/channels' },
  { key: 'playlist', done: false },
])
// 第一个还没完成的步骤（按钮突出显示）：酒店一般先接运营商线、建组播上联；
// 已经有频道（用 HTTP / m3u8 源，跳过了上联）就直接到最后一步
const firstTodo = computed(() => (props.channels > 0 ? 2 : props.uplinks > 0 ? 1 : 0))
function openPlaylist() {
  emit('playlist')
  if (props.channels > 0) finish() // 有频道又看过地址：引导完成
}
function finish() {
  try { localStorage.setItem(DONE_KEY, '1') } catch { /* 浏览器不让存：本次隐藏 */ }
  emit('done')
}
</script>

<script>
// 引导是否已完成（记在这个浏览器里）
export const DONE_KEY = 'iptv.onboard.done'
export function onboardDone() {
  try { return localStorage.getItem(DONE_KEY) === '1' } catch { return false }
}
</script>
