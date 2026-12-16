<template>
  <!-- 设置页保存栏：有未保存的改动时从内容区底部升起（左边距跟随外框，见 styles/overlay.css 的 .savebar）；
       “放弃更改”恢复到上次保存的内容，“保存”提交。#save 插槽可换成自己的保存按钮（如需要二次确认的 ConfirmButton）。 -->
  <div class="savebar" :class="{ show }" role="status" :aria-hidden="!show">
    <div class="msg"><span class="dot warn" /><span>{{ busy ? $t('savebar.saving') : $t('savebar.dirty') }}</span></div>
    <div class="btns">
      <button type="button" class="btn ghost" :disabled="busy" @click="$emit('reset')">{{ $t('savebar.reset') }}</button>
      <slot name="save">
        <button type="button" class="btn pri" :class="{ busy }" :disabled="!dirty || busy || disabled" @click="$emit('save')">{{ $t('common.save') }}</button>
      </slot>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, watch } from 'vue'

const props = defineProps({ dirty: Boolean, busy: Boolean, disabled: Boolean })
defineEmits(['save', 'reset'])
// 保存中保持显示（保存成功后页面 mark()，dirty 变为 false 再收起）
const show = computed(() => props.dirty || props.busy)
// 保存栏升起时给内容区底部留出空间，最后一行不被挡住
watch(show, (v) => document.body.classList.toggle('zq-has-save', v), { immediate: true })
onBeforeUnmount(() => document.body.classList.remove('zq-has-save'))
</script>
