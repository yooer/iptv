<template>
  <!-- 顶栏实时指标：CPU、内存、CPU 温度、外网上行、下行（每 5 秒，来自 live.js）；手机宽度只显示 CPU 和内存，温度和速率在较窄的宽度收起。
       没装路由系统时（没有外网线路监控），按基座自己看到的 WAN 口：没有 WAN 口或 WAN 口都没插线时显示“无外网”（各宽度都显示） -->
  <div class="zq-ts" :aria-label="$t('topst.label')">
    <span v-if="noWan" class="zq-ts-it zq-ts-nowan" role="status" :title="$t('topst.no_wan_hint')"><Icon name="world-off" :size="15" /><b>{{ $t('topst.no_wan') }}</b></span>
    <router-link to="/system/load" class="zq-ts-it" :title="$t('topst.cpu')"><Icon name="cpu" :size="15" /><span class="l">{{ $t('topst.cpu') }}</span><b class="num">{{ cpu }}</b></router-link>
    <router-link to="/system/load" class="zq-ts-it" :title="$t('topst.mem')"><Icon name="server" :size="15" /><span class="l">{{ $t('topst.mem') }}</span><b class="num">{{ mem }}</b></router-link>
    <router-link v-if="st.cpu_temp" to="/system/hardware" class="zq-ts-it zq-ts-temp" :class="{ hot: st.cpu_temp >= 85 }" :title="$t('topst.temp')">
      <Icon name="temp" :size="15" /><span class="l">{{ $t('topst.temp') }}</span><b class="num">{{ Math.round(st.cpu_temp) }} ℃</b>
    </router-link>
    <span class="zq-ts-it zq-ts-rate" :title="$t('topst.up')"><Icon name="arrow-up" :size="15" /><span class="l">{{ $t('topst.up') }}</span><b class="num"><TweenText :text="ready ? rate(live.wan.tx) : '-'" /></b></span>
    <span class="zq-ts-it zq-ts-rate" :title="$t('topst.down')"><Icon name="arrow-down" :size="15" /><span class="l">{{ $t('topst.down') }}</span><b class="num"><TweenText :text="ready ? rate(live.wan.rx) : '-'" /></b></span>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from '../components/Icon.vue'
import TweenText from '../components/TweenText.vue'
import { live } from '../live'
import { rate } from '../format'
import { session } from '../session'

const st = computed(() => live.status || {})
const ready = computed(() => live.measured) // 算出过实测速率之后才显示（之前显示“-”）
// 手机宽度空间小，CPU 取整
const narrow = typeof matchMedia === 'function' ? matchMedia('(max-width: 760px)') : null
const cpu = computed(() => (st.value.cpu_percent == null ? '-' : `${narrow?.matches ? Math.round(st.value.cpu_percent) : Math.round(st.value.cpu_percent * 10) / 10}%`))
const mem = computed(() => (st.value.mem_total ? `${Math.round(st.value.mem_used / st.value.mem_total * 100)}%` : '-'))
// 无外网（基座自己的判断；装了路由系统时顶栏按线路状态变色，不再显示）：采集到网口后，没有 WAN 口或 WAN 口都没插线
const noWan = computed(() => {
  if ((session.modules || []).some((m) => m.name === 'router') || !live.updated) return false
  const w = (live.ports || []).filter((p) => p.role === 'wan')
  return !w.length || !w.some((p) => p.link)
})
</script>

<style scoped>
.zq-ts-nowan, .zq-ts-nowan :deep(.zq-icon) { color: var(--danger); }
.zq-ts-temp.hot b { color: var(--warn); }
@media (max-width: 1240px) { .zq-ts-temp { display: none; } }
</style>
