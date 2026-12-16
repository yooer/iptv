<template>
  <!-- 分组管理：新增、改名（组里的频道一起改）、删除（频道变成未分组）、调整顺序（移动后马上保存） -->
  <Drawer :open="open" icon="list" :title="mt('grp.title')" :sub="mt('grp.hint')" @close="close">
    <div class="form">
      <div class="inl">
        <input v-model.trim="name" class="inp grow" maxlength="32" :placeholder="mt('grp.new_ph')" :aria-label="mt('grp.new_ph')" @keyup.enter="add" />
        <button type="button" class="btn pri" :disabled="!name || busy" @click="add"><Icon name="plus" :size="14" />{{ mt('grp.add') }}</button>
      </div>
      <Empty v-if="!items.length" icon="list" small :title="mt('grp.empty')" />
      <MoveList v-else v-model:items="items" :key-of="(g) => g.name">
        <template #default="{ item }">
          <div v-if="editing === item.name" class="inl">
            <input v-model.trim="newName" class="inp grow" maxlength="32" :aria-label="mt('grp.rename')" @keyup.enter="rename(item)" />
            <button type="button" class="btn sm ghost" :disabled="!newName || busy" @click="rename(item)"><Icon name="check" :size="14" />{{ mt('grp.save') }}</button>
            <button type="button" class="btn sm ghost" @click="editing = ''"><Icon name="x" :size="14" />{{ mt('grp.cancel') }}</button>
          </div>
          <div v-else class="gd-row">
            <span class="trunc">{{ item.name }}</span>
            <span class="faint gd-n">{{ mt('grp.channels', { n: item.channels }) }}</span>
            <span class="grow" />
            <button type="button" class="btn sm ghost" @click="startEdit(item)"><Icon name="edit" :size="14" />{{ mt('grp.rename') }}</button>
            <ConfirmButton btn-class="btn sm ghost danger" :message="mt('grp.delete_confirm', { name: item.name, n: item.channels })" :action="() => remove(item)">
              <Icon name="trash" :size="14" />{{ t('common.delete') }}
            </ConfirmButton>
          </div>
        </template>
      </MoveList>
      <Note v-if="error" kind="bad">{{ error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="close">{{ mt('grp.close') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ConfirmButton, Drawer, Empty, Icon, Note, errText, moduleApi, moduleT, t, toast } from '@zq/sdk'
import MoveList from './MoveList.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close', 'changed'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const items = ref([])
const saved = ref([]) // 服务器上的顺序
const name = ref('')
const editing = ref('')
const newName = ref('')
const busy = ref(false)
const error = ref('')
const orderChanged = computed(() => items.value.map((g) => g.name).join('\n') !== saved.value.join('\n'))

async function load() {
  const g = await api.get('/groups')
  items.value = g
  saved.value = g.map((x) => x.name)
}
watch(() => props.open, (o) => { if (o) { error.value = ''; name.value = ''; editing.value = ''; load().catch((e) => { error.value = errText(e) }) } })

// 每个操作成功后重新读取，并通知频道列表刷新
async function run(f, msg) {
  busy.value = true
  error.value = ''
  try {
    const r = await f()
    if (msg) toast(msg(r))
    await load()
    emit('changed')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
const add = () => name.value && run(() => api.post('/groups', { name: name.value }), () => { const n = name.value; name.value = ''; return mt('grp.added', { name: n }) })
function startEdit(g) { editing.value = g.name; newName.value = g.name }
const rename = (g) => newName.value && run(() => api.post('/groups/rename', { from: g.name, to: newName.value }), (r) => { editing.value = ''; return mt('grp.renamed', { n: r.channels }) })
const remove = (g) => run(() => api.post('/groups/delete', { name: g.name }), () => mt('grp.deleted', { name: g.name }))
// 拖动或上移、下移后马上保存顺序（连续移动时等停下来再存）
let orderTimer
const saveOrder = () => run(() => api.put('/groups/order', { names: items.value.map((g) => g.name) }))
watch(items, () => {
  clearTimeout(orderTimer)
  if (orderChanged.value) orderTimer = setTimeout(saveOrder, 600)
})
function close() {
  if (orderChanged.value) { // 还没存的顺序：马上存
    clearTimeout(orderTimer)
    saveOrder()
  }
  emit('close')
}
</script>

<style scoped>
.gd-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.gd-n { flex: none; font-size: var(--fs-12); }
</style>
