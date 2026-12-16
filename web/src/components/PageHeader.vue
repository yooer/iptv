<template>
  <!-- 页面标题栏：左侧标题和一行说明，右侧操作按钮（#actions 插槽） -->
  <div class="page-h">
    <div>
      <h2>{{ title }}<slot name="title" /></h2>
      <p v-if="hint || $slots.hint"><slot name="hint">{{ hint }}</slot></p>
    </div>
    <div v-if="$slots.actions" class="hdr-actions"><slot name="actions" /></div>
  </div>
</template>

<script setup>
defineProps({ title: String, hint: String })
</script>
