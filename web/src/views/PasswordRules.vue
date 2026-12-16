<template>
  <!-- 密码规则：满足的变绿打勾 -->
  <div class="pw-rules">
    <span v-for="r in rules" :key="r.text" :class="{ ok: r.ok }">
      <Icon :name="r.ok ? 'check' : 'x'" :size="14" />{{ r.text }}
    </span>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import Icon from '../components/Icon.vue'
import { t } from '../i18n'
const props = defineProps({ password: { type: String, default: '' } })
const rules = computed(() => [
  { text: t('password.rule_len', { n: 8 }), ok: [...props.password].length >= 8 },
  { text: t('password.rule_letter'), ok: /\p{L}/u.test(props.password) },
  { text: t('password.rule_digit'), ok: /\d/.test(props.password) },
])
</script>
