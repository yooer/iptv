<template>
  <!-- 标签输入：v-model 为数组。
       options（[{ value, label }]）：在框内下拉里选，选中的变成标签（× 删除），已选的不再出现在下拉里；
       free：自由输入，回车、逗号、空格或离开输入框时加入；粘贴多行 / 逗号分隔的内容一次加入多个。
       validate(value) 返回错误文字（空为通过），不通过的留在输入框里并提示；重复的提示“已添加”；
       required 时注册到 ZqForm（validate() 时为空会报错）；max 限制个数。 -->
  <div class="zq-field zq-tagin">
    <div class="tag-box" :class="{ err: shownErr, dis: disabled }" @click="focusInput">
      <span v-for="(v, i) in modelValue" :key="v + '|' + i" class="tag">
        <span class="tag-t">{{ labelOf(v) }}</span>
        <button v-if="!disabled" type="button" :title="$t('common.delete')" :aria-label="$t('tag.remove', { v: labelOf(v) })" @click.stop="remove(i)"><Icon name="x" :size="12" /></button>
      </span>
      <template v-if="!disabled && !full">
        <input v-if="free" :id="id" ref="inp" v-model="text" class="tag-in" :class="{ mono }" :placeholder="modelValue.length ? '' : placeholder || $t('tag.free_ph')"
          :aria-invalid="!!shownErr" @keydown="onKey" @paste="onPaste" @blur="onBlur" @input="err = ''" />
        <select v-else :id="id" ref="inp" class="tag-sel" :aria-invalid="!!shownErr" @change="pick($event)">
          <option value="">{{ placeholder || $t('tag.pick_ph') }}</option>
          <option v-for="o in rest" :key="o.value" :value="o.value">{{ o.label }}</option>
        </select>
      </template>
      <span v-else-if="!modelValue.length" class="empty-t">{{ disabled ? '—' : '' }}</span>
    </div>
    <div v-if="shownErr" class="err-msg">{{ shownErr }}</div>
    <div v-else-if="note" class="err-msg warn">{{ note }}</div>
  </div>
</template>

<script setup>
import { computed, inject, onUnmounted, ref } from 'vue'
import Icon from './Icon.vue'
import { t } from '../i18n'

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  options: Array, // [{ value, label }]：下拉选择模式
  free: Boolean, // 自由输入模式
  validate: Function, // (value) => 错误文字 | ''
  required: Boolean,
  max: Number,
  placeholder: String,
  disabled: Boolean,
  mono: Boolean, // 输入框等宽字体（地址、域名）
  id: String,
  // 自由输入时的分隔符：默认逗号（中英文）、分号、空白、换行
  separator: { type: RegExp, default: () => /[,，;；\s]+/ },
})
const emit = defineEmits(['update:modelValue', 'change'])
const text = ref('')
const err = ref('')
const note = ref('') // 重复等提示（橙色，不算错误）
const touched = ref(false)
const inp = ref(null)

const optMap = computed(() => Object.fromEntries((props.options || []).map((o) => [String(o.value), o.label])))
const labelOf = (v) => optMap.value[String(v)] ?? v
const rest = computed(() => (props.options || []).filter((o) => !props.modelValue.some((v) => String(v) === String(o.value))))
const full = computed(() => props.max > 0 && props.modelValue.length >= props.max)
const reqErr = computed(() => (props.required && !props.modelValue.length ? t('tag.required') : ''))
const shownErr = computed(() => err.value || (touched.value ? reqErr.value : ''))

function setList(list) {
  emit('update:modelValue', list)
  emit('change', list)
}
function remove(i) {
  const list = [...props.modelValue]
  list.splice(i, 1)
  note.value = ''
  setList(list)
}
// 加入一批值：逐个校验，重复的跳过并提示；遇到错误停下，把这个和后面的留在输入框里
function addMany(vals) {
  const list = [...props.modelValue]
  const dup = []
  let left = []
  err.value = ''
  for (let i = 0; i < vals.length; i++) {
    const v = vals[i]
    if (list.includes(v)) { dup.push(v); continue }
    if (props.max > 0 && list.length >= props.max) { err.value = t('tag.max', { n: props.max }); left = vals.slice(i); break }
    const e = props.validate ? props.validate(v) : ''
    if (e) { err.value = e; left = vals.slice(i); break }
    list.push(v)
  }
  note.value = dup.length ? t('tag.dup', { v: dup.join(t('list.sep')) }) : ''
  if (list.length !== props.modelValue.length) setList(list)
  return left
}
function commit() {
  const vals = text.value.split(props.separator).map((x) => x.trim()).filter(Boolean)
  if (!vals.length) { text.value = ''; return }
  text.value = addMany(vals).join(' ')
}
function onKey(e) {
  if (e.key === 'Enter' || e.key === ',' || e.key === '，' || e.key === ';') {
    e.preventDefault()
    commit()
  } else if (e.key === 'Backspace' && !text.value && props.modelValue.length) {
    remove(props.modelValue.length - 1)
  }
}
function onPaste(e) {
  const s = e.clipboardData?.getData('text') || ''
  if (!props.separator.test(s)) return
  e.preventDefault()
  text.value = (text.value + ' ' + s).trim()
  commit()
}
function onBlur() {
  touched.value = true
  commit()
}
function pick(e) {
  const v = e.target.value
  e.target.value = ''
  if (!v) return
  const o = (props.options || []).find((x) => String(x.value) === v)
  addMany([o ? o.value : v])
  touched.value = true
}
function focusInput(e) {
  if (e.target === e.currentTarget) inp.value?.focus()
}

const form = inject('zqForm', null)
if (form) {
  onUnmounted(form.register({
    // 输入框里还有没加进去的内容也算错误（提示先回车加入或删掉）
    valid: () => { if (props.free && text.value.trim()) commit(); return !reqErr.value && !err.value },
    touch: () => { touched.value = true },
  }))
}
defineExpose({ commit, focus: () => inp.value?.focus() })
</script>
