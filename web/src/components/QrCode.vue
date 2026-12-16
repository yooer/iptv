<template>
  <img v-if="src" class="zq-qr" :src="src" :width="size" :height="size" :alt="alt || text" />
</template>

<script setup>
// 二维码公共组件：text 为内容，size 为显示边长（像素）。用 qrcode-generator 生成 GIF data URL（不用内联 svg）
import { computed } from 'vue'
import qrcode from 'qrcode-generator'

const props = defineProps({ text: { type: String, required: true }, size: { type: Number, default: 160 }, alt: String })
const src = computed(() => {
  if (!props.text) return ''
  try {
    const q = qrcode(0, 'M')
    q.addData(props.text)
    q.make()
    // 每个模块的像素数按目标尺寸取整，图片再按 size 缩放显示
    const cell = Math.max(2, Math.floor(props.size / (q.getModuleCount() + 4)))
    return q.createDataURL(cell, 2)
  } catch { return '' }
})
</script>
