<template>
  <!-- 调整频道顺序：拖动或上移、下移，保存时把这些频道原来的频道号按新顺序重新分配（号码集合不变，空档保留） -->
  <Drawer :open="open" icon="arrows-up-down" size="wide" :title="mt('order.title')" :sub="mt('order.hint')" @close="emit('close')">
    <div class="form">
      <div class="inl">
        <label for="od-scope" class="muted od-l">{{ mt('order.scope') }}</label>
        <select id="od-scope" v-model="scope" class="sel">
          <option value="*">{{ mt('ch.all_groups') }}</option>
          <option v-for="g in groups" :key="g" :value="g">{{ g }}</option>
          <option value="">{{ mt('grp.none') }}</option>
        </select>
      </div>
      <div v-if="unnumbered" class="hint">{{ mt('order.unnumbered', { n: unnumbered }) }}</div>
      <Empty v-if="!items.length" icon="list" small :title="mt('order.empty')" />
      <MoveList v-else v-model:items="items" :key-of="(c) => c.id">
        <template #default="{ item, index }">
          <div class="od-row">
            <span class="num od-old"><s v-if="item.no !== nos[index]" class="faint">{{ item.no }}</s></span>
            <b class="num od-new" :class="{ chg: item.no !== nos[index] }">{{ nos[index] }}</b>
            <span class="trunc">{{ item.name }}</span>
            <span v-if="item.group && scope === '*'" class="faint od-g">{{ item.group }}</span>
            <Badge v-if="item.multicast && item.no !== nos[index]" kind="warn">{{ mt('order.mc_change') }}</Badge>
          </div>
        </template>
      </MoveList>
      <Note v-if="error" kind="bad">{{ error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ mt('grp.cancel') }}</button>
      <ConfirmButton btn-class="btn pri" :danger="false" :disabled="!changed || busy" :action="save"
        :message="mt('order.confirm', { n: changed }) + (mcChanged ? mt('order.confirm_mc', { n: mcChanged }) : '')">
        {{ mt('order.save') }}
      </ConfirmButton>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { Badge, ConfirmButton, Drawer, Empty, Note, errText, moduleApi, moduleT, toast } from '@zq/sdk'
import MoveList from './MoveList.vue'

const props = defineProps({ open: Boolean, channels: Array, groups: Array })
const emit = defineEmits(['close', 'changed'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const scope = ref('*')
const items = ref([])
const busy = ref(false)
const error = ref('')

const inScope = (c) => scope.value === '*' || (c.group || '') === scope.value
// 按当前频道号排好的这一范围的频道；没有频道号的不能排
function reset() {
  error.value = ''
  items.value = props.channels.filter((c) => inScope(c) && c.no > 0).sort((a, b) => a.no - b.no || a.name.localeCompare(b.name))
}
watch(() => props.open, (o) => { if (o) { scope.value = '*'; reset() } })
watch(scope, reset)
const unnumbered = computed(() => props.channels.filter((c) => inScope(c) && !(c.no > 0)).length)
// 新频道号：原来的号码从小到大依次分给新顺序
const nos = computed(() => items.value.map((c) => c.no).sort((a, b) => a - b))
const changed = computed(() => items.value.filter((c, i) => c.no !== nos.value[i]).length)
const mcChanged = computed(() => items.value.filter((c, i) => c.multicast && c.no !== nos.value[i]).length)

async function save() {
  busy.value = true
  error.value = ''
  try {
    const r = await api.put('/channels/order', { ids: items.value.map((c) => c.id) })
    toast(mt('order.saved', { n: r.changed }))
    emit('changed')
    emit('close')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>

<style scoped>
.od-l { flex: none; }
.od-row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.od-old { flex: none; width: 3em; text-align: right; }
.od-new { flex: none; width: 3em; }
.od-g { flex: none; font-size: var(--fs-12); }
.od-new.chg { color: var(--accent); }
@media (max-width: 760px) { .od-g { display: none; } }
</style>
