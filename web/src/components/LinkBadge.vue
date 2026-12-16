<template>
  <!-- 网口连接状态：未连接灰；100M 琥珀、1000M 绿、2.5G/5G 青、10G 蓝紫、25G 及以上靛蓝；异常红；有收发时闪烁；光口带“光”标记 -->
  <span class="zq-link" :class="['zq-link-' + level, { 'zq-link-blink': active && link && !error }]">
    <span class="zq-link-dot"></span>{{ text }}<span v-if="media === 'fibre'" class="zq-link-media" :title="t('link.fibre_hint')">{{ t('link.fibre') }}</span>
  </span>
</template>

<script setup>
import { computed } from 'vue'
import { t } from '../i18n'
import { linkLevel, speedText } from './linkspeed'

const props = defineProps({
  link: Boolean, // 是否插了网线
  speed: Number, // Mbps
  duplex: String, // full / half
  active: Boolean, // 有收发活动
  error: Boolean, // 链路或业务异常
  media: String, // fibre / copper / dac
})
const level = computed(() => linkLevel(props.link, props.speed, props.error))
const text = computed(() => {
  if (props.error) return t('link.error')
  if (!props.link) return t('link.down')
  const d = props.duplex === 'half' ? t('link.half') : props.duplex === 'full' ? t('link.full') : ''
  return [speedText(props.speed || 0) || t('link.up'), d].filter(Boolean).join(' ')
})
</script>
