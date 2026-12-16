<template>
  <!-- 物理网口（首页接口状态、接口设置页共用）：电口 RJ45 / 光口 SFP 外形（icons/port-rj45.svg、port-sfp.svg），
       连接指示灯和速率文字按速率着色（100M 琥珀、1000M 绿、2.5G/5G 青、10G 蓝紫、25G 及以上靛蓝，见 --link-*），有收发时活动灯闪烁；
       光口带“光”标记；悬停浮起、指示灯发光。role / roleKind：下面的角色标签（LAN1、WAN1、空闲…）；faults：右上角故障数（如 1/2，整块标红）。
       tone：顶部角色色条（wan 外网蓝、lan 内网青、biz 被业务模块占用紫，空闲不传）。
       点击发出 click（页面决定跳转或打开抽屉）；selected 为选中状态。 -->
  <button type="button" class="zq-nic" :class="['sp-' + level, tone ? 'tone-' + tone : '', { up: link, act: active && link, fault: !!faults || error, on: selected }]"
    :aria-pressed="selected" :aria-label="aria" @click="$emit('click', name)">
    <Badge v-if="faults" kind="bad" class="zq-nic-fault num">{{ faults }}</Badge>
    <span class="zq-nic-art"><Icon :name="fibre ? 'port-sfp' : 'port-rj45'" :size="size" /></span>
    <b class="mono zq-nic-name">{{ name }}</b>
    <Badge v-if="role" :kind="roleKind" class="zq-nic-role">{{ role }}</Badge>
    <span class="zq-nic-sp num">{{ spText }}<span v-if="fibre" class="zq-link-media" :title="t('link.fibre_hint')">{{ t('link.fibre') }}</span></span>
  </button>
</template>

<script setup>
import { computed } from 'vue'
import Badge from './Badge.vue'
import Icon from './Icon.vue'
import { t } from '../i18n'
import { linkLevel, speedText } from './linkspeed'

const props = defineProps({
  name: { type: String, required: true }, // 网口名 eth0
  link: Boolean,      // 插了网线
  speed: Number,      // Mbps
  media: String,      // fibre 光口 / copper 电口 / dac 直连铜缆（按电口画）
  active: Boolean,    // 有收发
  error: Boolean,     // 异常（整块标红）
  role: String,       // 角色文字
  roleKind: String,   // 角色标签颜色（Badge 的 kind：wan / lan / biz / line）
  tone: String,       // 顶部角色色条：wan / lan / biz
  faults: String,     // 故障数文字，如 1/2
  downText: String,   // 没插线时的文字（默认“未连接”）
  selected: Boolean,
  size: { type: Number, default: 46 },
})
defineEmits(['click'])
const fibre = computed(() => props.media === 'fibre')
const level = computed(() => linkLevel(props.link, props.speed, false))
const spText = computed(() => (!props.link ? props.downText || t('link.down') : speedText(props.speed, true) || t('link.up')))
const aria = computed(() => [props.name, props.role, spText.value, fibre.value ? t('link.fibre') : ''].filter(Boolean).join(' '))
</script>
