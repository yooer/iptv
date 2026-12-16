<template>
  <!-- 表单：内部的 IpInput / MacInput / MaskSelect / GroupSelect / AddrList 有错误时不提交，显示错误并定位到第一个错误 -->
  <form ref="el" novalidate @submit.prevent="submit"><slot /></form>
</template>

<script setup>
import { provide, ref } from 'vue'

const emit = defineEmits(['submit'])
const el = ref(null)
const fields = new Set()
// 输入组件注册自己的校验函数：valid() 返回 true 表示通过；touch() 让它显示错误
provide('zqForm', {
  register(f) { fields.add(f); return () => fields.delete(f) },
})

// validate 校验全部输入组件，返回是否通过（抽屉、弹窗的保存按钮在表单外，调用它即可）
function validate() {
  let ok = true
  for (const f of fields) {
    f.touch()
    if (!f.valid()) ok = false
  }
  if (!ok) {
    // 错误文字在下一帧才渲染出来：等一下再定位
    requestAnimationFrame(() => {
      const bad = el.value?.querySelector('.err, .is-invalid, [aria-invalid="true"], .has-err .inp')
      bad?.scrollIntoView({ block: 'center', behavior: 'smooth' })
      bad?.focus({ preventScroll: true })
    })
  }
  return ok
}
function submit() { if (validate()) emit('submit') }
defineExpose({ validate })
</script>
