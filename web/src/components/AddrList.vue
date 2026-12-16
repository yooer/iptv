<template>
  <!-- 地址输入：在“地址列表”和“分组”之间切换。地址每行一个（也可以用逗号、空格分隔），单个 IP、网段（a.b.c.d/n）、
       范围（a-b）可以混填（MAC 模式填 MAC）；格式不对时实时指出第几项。v-model 为地址数组，v-model:group 为分组 ID。 -->
  <div class="zq-field zq-addr">
    <Seg v-if="groups" class="zq-addr-mode" size="sm" :model-value="mode" :options="modes" @update:model-value="setMode" />
    <template v-if="mode === 'group'">
      <div class="inl">
        <select class="sel" :class="{ err: touched && required && !group }" :value="group" @change="$emit('update:group', $event.target.value)" @blur="touched = true">
          <option value="" disabled>{{ $t('addr.choose_group') }}</option>
          <option v-for="g in list" :key="g.id" :value="g.id">{{ g.entries ? $t('addr.group_n', { name: g.name, n: g.entries.length }) : g.name }}</option>
        </select>
        <!-- 分组快捷操作：就地新建、刷新列表（不用离开当前表单）、新标签页打开分组管理 -->
        <template v-if="actions">
          <button v-if="actions.create" type="button" class="btn" @click="openNew"><Icon name="plus" :size="15" />{{ $t('addr.new_group') }}</button>
          <button v-if="actions.reload" type="button" class="btn" :title="$t('addr.refresh_groups')" :disabled="refreshing" @click="refresh"><Icon name="refresh" :size="15" :class="{ 'zq-spin': refreshing }" />{{ $t('common.refresh') }}</button>
        </template>
      </div>
      <div v-if="touched && required && !group" class="err-msg">{{ $t('addr.choose_group') }}</div>
      <div v-if="lostGroup" class="err-msg warn">{{ $t('addr.group_gone') }}</div>
      <div v-if="actions?.manage" class="help"><a :href="actions.manage" target="_blank" rel="noopener">{{ $t('addr.manage_groups') }}</a></div>
      <div v-if="nw.open" class="subbox">
        <input v-model.trim="nw.name" class="inp" maxlength="32" :placeholder="$t('addr.new_group_name')" @keydown.enter.prevent />
        <textarea v-model="nw.entries" class="inp mono" rows="3" :placeholder="mac ? 'AA:BB:CC:00:00:01' : $t('addr.placeholder')" />
        <div v-if="nw.error" class="err-msg">{{ nw.error }}</div>
        <div class="btns">
          <button type="button" class="btn ghost sm" @click="nw.open = false">{{ $t('common.cancel') }}</button>
          <button type="button" class="btn pri sm" :class="{ busy: nw.busy }" :disabled="nw.busy || !nw.name" @click="createGroup">{{ $t('addr.create_select') }}</button>
        </div>
      </div>
    </template>
    <template v-else>
      <textarea class="inp mono block" :class="{ err: touched && errors.length }" :aria-invalid="touched && errors.length > 0" :rows="rows"
        :placeholder="placeholder || (mac ? 'AA:BB:CC:00:00:01' : $t('addr.placeholder'))" :value="text" @input="onInput" @blur="touched = true" />
      <div v-if="touched && errors.length" class="err-msg">
        <div v-for="e in errors.slice(0, 5)" :key="e.n">{{ $t('addr.bad_item', { n: e.n, v: e.v }) }}</div>
        <div v-if="errors.length > 5">{{ $t('addr.more_errors', { n: errors.length - 5 }) }}</div>
      </div>
      <div v-else class="help">{{ mac ? $t('addr.mac_hint', { max }) : $t('addr.hint', { max }) }}</div>
    </template>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, reactive, ref, watch } from 'vue'
import { isCIDR, isIPv4, isMAC } from '../validate'
import { errText, t } from '../i18n'
import Icon from './Icon.vue'
import Seg from './Seg.vue'

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  group: { type: String, default: '' },
  groups: Array, // [{ id, name }]；不传就只有地址列表
  mac: Boolean, // MAC 模式
  max: { type: Number, default: 32 },
  rows: { type: Number, default: 3 },
  required: Boolean,
  placeholder: String,
  // 分组快捷操作：{ reload: async () => 新的分组列表, create: async ({ name, entries }) => 新分组 ID, manage: 分组管理页地址 }
  actions: Object,
})
const emit = defineEmits(['update:modelValue', 'update:group'])
const mode = ref(props.group ? 'group' : 'list')
const modes = computed(() => [
  { value: 'list', label: props.mac ? t('addr.mac_list') : t('addr.list') },
  { value: 'group', label: props.mac ? t('addr.mac_group') : t('addr.group') },
])
const text = ref(props.modelValue.join('\n'))
const touched = ref(false)

// ---------- 分组列表（可在本组件里刷新、新建，不必刷新页面） ----------
const list = ref(props.groups || [])
watch(() => props.groups, (g) => { list.value = g || [] })
const refreshing = ref(false)
const lostGroup = computed(() => mode.value === 'group' && !!props.group && list.value.length > 0 && !list.value.some((g) => g.id === props.group))
async function refresh() {
  refreshing.value = true
  try { list.value = (await props.actions.reload()) || [] } catch { /* 刷新失败时保留原列表 */ } finally { refreshing.value = false }
}
const nw = reactive({ open: false, name: '', entries: '', busy: false, error: '' })
function openNew() { Object.assign(nw, { open: !nw.open, name: '', entries: '', error: '' }) }
async function createGroup() {
  nw.busy = true
  nw.error = ''
  try {
    const id = await props.actions.create({ name: nw.name, entries: nw.entries })
    if (props.actions.reload) list.value = (await props.actions.reload()) || list.value
    else list.value = [...list.value, { id, name: nw.name, entries: split(nw.entries) }]
    emit('update:group', id)
    nw.open = false
  } catch (e) { nw.error = errText(e) } finally { nw.busy = false }
}
watch(() => props.modelValue, (v) => { if (v.join('\n') !== split(text.value).join('\n')) text.value = v.join('\n') })
watch(() => props.group, (g) => { if (g) mode.value = 'group' })

const split = (s) => s.split(/[\s,，;；]+/).map((x) => x.trim()).filter(Boolean)
const isRange = (x) => { const p = x.split('-'); return p.length === 2 && isIPv4(p[0].trim()) && isIPv4(p[1].trim()) }
const valid = (x) => (props.mac ? isMAC(x) : isIPv4(x) || isCIDR(x) || isRange(x))
const errors = computed(() => {
  if (mode.value !== 'list') return []
  const items = split(text.value)
  const out = items.map((v, i) => ({ n: i + 1, v })).filter((e) => !valid(e.v))
  if (items.length > props.max) out.push({ n: items.length, v: `> ${props.max}` })
  if (props.required && !items.length) out.push({ n: 1, v: '—' })
  return out
})
function onInput(e) {
  text.value = e.target.value
  emit('update:modelValue', split(text.value))
}
function setMode(m) {
  mode.value = m
  if (m === 'list') emit('update:group', '')
  else emit('update:modelValue', [])
}

const form = inject('zqForm', null)
if (form) onUnmounted(form.register({ valid: () => (mode.value === 'group' ? !props.required || !!props.group : !errors.value.length), touch: () => (touched.value = true) }))
</script>

<style scoped>
.zq-addr-mode { margin-bottom: 8px; }
.help { margin-top: 4px; }
</style>
