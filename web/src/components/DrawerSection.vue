<template>
  <!-- 抽屉里的分节：带主色竖条的标题（如“概况 / 设置 / 编辑”）+ 内容；#actions 放在标题右侧的小按钮（如“复制全部”） -->
  <section class="dr-sec">
    <div v-if="title || $slots.actions" class="dr-sec-h">
      <h4>{{ title }}</h4>
      <div v-if="$slots.actions" class="dr-sec-a"><slot name="actions" /></div>
    </div>
    <slot />
  </section>
</template>

<script setup>
defineProps({ title: String })
</script>
