<template>
  <!-- 卡片：标题前可带图标（主色），标题下一行说明，右侧 #actions 放按钮；collapsible 时最右边是圆形折叠按钮，
       折叠状态按 collapse-key 记在浏览器里（不传 key 只在本次页面里记住）。
       默认插槽是内容（带 .card-b 内边距）；flush 时内容不加内边距（放表格、.srows 设置行）。#title 插槽追加在标题文字后面（如标签）。 -->
  <section class="card zq-card" :class="{ folded }">
    <div v-if="title || $slots.title || $slots.actions || collapsible" class="card-h">
      <div>
        <h3><Icon v-if="icon" :name="icon" :size="18" class="ci" /><span class="card-tt">{{ title }}</span><slot name="title" /></h3>
        <p v-if="sub || $slots.sub"><slot name="sub">{{ sub }}</slot></p>
      </div>
      <div v-if="$slots.actions || collapsible" class="hd-r">
        <slot name="actions" />
        <button v-if="collapsible" type="button" class="icon-btn fold" :aria-expanded="!folded" :title="$t(folded ? 'common.expand' : 'common.collapse')"
          :aria-label="$t(folded ? 'common.expand' : 'common.collapse')" @click="toggle"><Icon name="chevron-up" :size="16" /></button>
      </div>
    </div>
    <div v-show="!folded" class="fold-b">
      <slot v-if="flush" />
      <div v-else class="card-b"><slot /></div>
      <slot name="footer" />
    </div>
  </section>
</template>

<script setup>
import Icon from './Icon.vue'
import { useFold } from '../fold'

const props = defineProps({
  title: String,
  icon: String, // 标题前的图标（web/src/icons 里的名字）
  sub: String, // 标题下的说明
  collapsible: Boolean,
  collapseKey: String, // 折叠状态在浏览器里的记录名（每张卡片不同，如 'router.dhcp.pools'）
  collapsed: Boolean, // 默认是否折叠（浏览器里记过的优先）
  flush: Boolean, // 内容不加内边距
})
const { folded, toggle } = useFold(() => (props.collapsible ? props.collapseKey : ''), props.collapsed)
defineExpose({ folded, toggle })
</script>
