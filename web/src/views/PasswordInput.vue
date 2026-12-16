<template>
  <!-- 密码输入框：右侧按钮切换显示 / 隐藏；id 等属性传给里面的 input（label for 可用） -->
  <div class="pw-inp">
    <input v-bind="$attrs" :type="show ? 'text' : 'password'" class="inp" :value="modelValue" :placeholder="placeholder"
      :autocomplete="autocomplete" spellcheck="false" @input="$emit('update:modelValue', $event.target.value)" />
    <button type="button" class="pw-eye" :title="show ? $t('common.hide_password') : $t('common.show_password')"
      :aria-label="show ? $t('common.hide_password') : $t('common.show_password')" :aria-pressed="show" @click="show = !show">
      <Icon :name="show ? 'eye-off' : 'eye'" :size="18" />
    </button>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import Icon from '../components/Icon.vue'
defineOptions({ inheritAttrs: false })
defineProps({ modelValue: String, placeholder: String, autocomplete: { type: String, default: 'current-password' } })
defineEmits(['update:modelValue'])
const show = ref(false)
</script>
