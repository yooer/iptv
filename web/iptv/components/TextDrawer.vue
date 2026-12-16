<template>
  <!-- 文本模式：按 TXT 频道表编辑全部频道；有错误时按行列出 -->
  <Drawer :open="open" icon="file-text" size="wide" :title="mt('text.title')" :sub="mt('text.hint')" @close="emit('close')">
    <div class="form">
      <textarea v-model="value" class="inp mono tx-area" rows="22" spellcheck="false" :aria-label="mt('text.title')" />
      <Note v-if="errors.length" kind="bad" :title="mt('text.errors', { n: count })">
        <div v-for="(e, i) in errors" :key="i">{{ mt('text.line', { n: e.line }) }}{{ errText(e) }}</div>
      </Note>
      <Note v-if="error" kind="bad">{{ error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ t('common.cancel') }}</button>
      <!-- 频道表读出来之前不能保存：空文本保存会删光全部频道 -->
      <ConfirmButton btn-class="btn pri" :danger="removed > 0" :disabled="!loaded" :message="confirmText" :action="save">{{ t('common.save') }}</ConfirmButton>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ConfirmButton, Drawer, Note, errText, moduleApi, moduleT, t, toast } from '@zq/sdk'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close', 'saved'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const value = ref('')
const errors = ref([])
const count = ref(0)
const error = ref('')
const loaded = ref(false)
const orig = ref(new Set()) // 读出来时的频道名
const allowAll = ref(false) // 要删光全部频道时，第一次保存只提示，再点一次才真的保存

// 频道表里的频道名（和后端一样按名称对应：忽略大小写，“分组,#genre#”行和注释不算）
function names(text) {
  const out = new Set()
  for (const raw of text.split(/\r?\n/)) {
    const l = raw.trim()
    if (!l || l.startsWith('#') || l.startsWith('//')) continue
    const cols = l.replace(/，/g, ',').split(',').map((c) => c.trim())
    if (cols.length >= 2 && cols[1] === '#genre#') continue
    if (cols[0]) out.add(cols[0].toLowerCase())
  }
  return out
}
const removed = computed(() => { const now = names(value.value); return [...orig.value].filter((n) => !now.has(n)).length })
const removeAll = computed(() => orig.value.size > 0 && removed.value === orig.value.size)
const confirmText = computed(() => (removeAll.value ? mt('text.confirm_all', { n: removed.value })
  : removed.value ? mt('text.confirm_del', { n: removed.value }) : mt('text.confirm')))

watch(() => props.open, async (o) => {
  if (!o) return
  value.value = ''
  errors.value = []
  error.value = ''
  loaded.value = false
  allowAll.value = false
  orig.value = new Set()
  try {
    value.value = (await api.get('/channels/text')).text
    orig.value = names(value.value)
    loaded.value = true
  } catch (e) { error.value = mt('text.load_failed', { err: errText(e) }) }
})
async function save() {
  errors.value = []
  error.value = ''
  if (removeAll.value && !allowAll.value) { // 删光全部频道：多拦一次
    allowAll.value = true
    error.value = mt('text.all_again', { n: removed.value })
    return
  }
  try {
    const r = await api.put('/channels/text', { text: value.value })
    toast(mt('text.saved', r))
    emit('saved')
    emit('close')
  } catch (e) {
    if (e.code === 'iptv.text_lines') {
      errors.value = e.params?.lines || []
      count.value = e.params?.count || errors.value.length
    } else error.value = errText(e)
  }
}
</script>

<style scoped>
.tx-area { min-height: 50vh; white-space: pre; overflow-wrap: normal; }
</style>
