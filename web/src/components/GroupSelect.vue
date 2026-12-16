<template>
  <!-- 分组下拉（IP / MAC 分组）：显示成员数；可就地新建分组、刷新列表（不必刷新页面），新标签页打开分组管理。
       v-model 为分组 ID；none 有值时第一项是“不选”（值为空）。 -->
  <div class="zq-field">
    <div class="inl">
      <select class="sel" :class="{ err: touched && required && !modelValue }" :value="modelValue" @change="$emit('update:modelValue', $event.target.value)" @blur="touched = true">
        <option v-if="none" value="">{{ none }}</option>
        <option v-else value="" disabled>{{ $t('addr.choose_group') }}</option>
        <option v-for="g in list" :key="g.id" :value="g.id">{{ g.entries ? $t('addr.group_n', { name: g.name, n: g.entries.length }) : g.name }}</option>
      </select>
      <template v-if="actions">
        <button v-if="actions.create" type="button" class="btn" @click="openNew"><Icon name="plus" :size="15" />{{ $t('addr.new_group') }}</button>
        <button v-if="actions.reload" type="button" class="btn" :title="$t('addr.refresh_groups')" :disabled="refreshing" @click="refresh"><Icon name="refresh" :size="15" :class="{ 'zq-spin': refreshing }" />{{ $t('common.refresh') }}</button>
      </template>
    </div>
    <div v-if="touched && required && !modelValue" class="err-msg">{{ $t('addr.choose_group') }}</div>
    <div v-if="lost" class="err-msg warn">{{ $t('addr.group_gone') }}</div>
    <div v-if="actions?.manage" class="help"><a :href="actions.manage" target="_blank" rel="noopener">{{ $t('addr.manage_groups') }}</a></div>
    <div v-if="nw.open" class="subbox">
      <input v-model.trim="nw.name" class="inp" maxlength="32" :placeholder="$t('addr.new_group_name')" @keydown.enter.prevent />
      <textarea v-model="nw.entries" class="inp mono" rows="3" :placeholder="mac ? 'AA:BB:CC:00:00:01' : $t('addr.placeholder')" />
      <div v-if="nw.error" class="err-msg">{{ nw.error }}</div>
      <div class="btns">
        <button type="button" class="btn ghost sm" @click="nw.open = false">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn pri sm" :class="{ busy: nw.busy }" :disabled="nw.busy || !nw.name" @click="create">{{ $t('addr.create_select') }}</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, reactive, ref, watch } from 'vue'
import { errText } from '../i18n'
import Icon from './Icon.vue'

const props = defineProps({
  modelValue: { type: String, default: '' },
  groups: { type: Array, default: () => [] }, // [{ id, name, entries }]
  // { reload: async () => 新的分组列表, create: async ({ name, entries }) => 新分组 ID, manage: 分组管理页地址 }
  actions: Object,
  mac: Boolean,
  none: String, // “不选”这一项的文字；不传则必须选一个
  required: Boolean,
})
const emit = defineEmits(['update:modelValue'])
const list = ref(props.groups)
watch(() => props.groups, (g) => { list.value = g || [] })
const lost = computed(() => !!props.modelValue && list.value.length > 0 && !list.value.some((g) => g.id === props.modelValue))
const refreshing = ref(false)
async function refresh() {
  refreshing.value = true
  try { list.value = (await props.actions.reload()) || [] } catch { /* 刷新失败时保留原列表 */ } finally { refreshing.value = false }
}
const touched = ref(false)
const form = inject('zqForm', null)
if (form) onUnmounted(form.register({ valid: () => !props.required || !!props.modelValue, touch: () => (touched.value = true) }))
const nw = reactive({ open: false, name: '', entries: '', busy: false, error: '' })
function openNew() { Object.assign(nw, { open: !nw.open, name: '', entries: '', error: '' }) }
async function create() {
  nw.busy = true
  nw.error = ''
  try {
    const id = await props.actions.create({ name: nw.name, entries: nw.entries })
    if (props.actions.reload) list.value = (await props.actions.reload()) || list.value
    emit('update:modelValue', id)
    nw.open = false
  } catch (e) { nw.error = errText(e) } finally { nw.busy = false }
}
</script>
