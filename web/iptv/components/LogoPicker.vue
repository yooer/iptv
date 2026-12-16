<template>
  <!-- 从台标库里给频道选台标：搜索名称选一个；“自动匹配”按频道名配；“不用台标库”。用台标地址模板时，库里没有的名称点“按名称取”当场去取 -->
  <div class="lp">
    <div class="inl">
      <input v-model.trim="q" class="inp grow" :placeholder="mt('logo.search_ph')" :aria-label="mt('logo.search_ph')" @input="search" />
      <button v-if="mode === 'template' && q" type="button" class="btn sm" :disabled="busy" @click="pick(q)">{{ mt('logo.fetch_name') }}</button>
    </div>
    <div class="inl lp-opts">
      <button type="button" class="btn sm ghost" :class="{ pri: current === '' }" @click="pick('')">{{ mt('logo.auto') }}</button>
      <button type="button" class="btn sm ghost" :class="{ pri: current === '-' }" @click="pick('-')">{{ mt('logo.none') }}</button>
    </div>
    <div v-if="items.length" class="lp-grid">
      <button v-for="it in items" :key="it.key" type="button" class="lp-it" :class="{ on: it.key === current }" :title="it.name" @click="pick(it.key)">
        <img :src="imgUrl(it)" alt="" loading="lazy" />
        <span class="trunc">{{ it.key }}</span>
      </button>
    </div>
    <div v-else class="hint">{{ mode ? mt('logo.no_match') : mt('logo.lib_off') }}</div>
    <Note v-if="error" kind="bad">{{ error }}</Note>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { Note, errText, moduleApi, moduleT, toast } from '@zq/sdk'

// id：频道；name：频道名（默认搜索词）；current：当前手动选的（空为自动，"-" 为不用台标库）
const props = defineProps({ id: String, name: String, current: { type: String, default: '' } })
const emit = defineEmits(['changed'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const q = ref('')
const items = ref([])
const busy = ref(false)
const error = ref('')
const mode = ref('') // 台标库来源：空为还没选，template / pack
const imgUrl = (it) => `/api/m/iptv/logos/image?key=${encodeURIComponent(it.key)}&v=${it.at}`

let timer
function search() {
  clearTimeout(timer)
  timer = setTimeout(async () => {
    try { items.value = await api.get('/logos/search?q=' + encodeURIComponent(q.value)) } catch (e) { error.value = errText(e) }
  }, 250)
}
onMounted(async () => {
  q.value = props.name || ''
  search()
  try { mode.value = (await api.get('/logos')).mode } catch { /* 前台等没有权限：不显示 */ }
})

async function pick(key) {
  busy.value = true
  error.value = ''
  try {
    await api.put(`/channels/${props.id}/logo-key`, { key })
    toast(mt('logo.saved'))
    emit('changed', key)
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>

<style scoped>
.lp { display: flex; flex-direction: column; gap: 8px; }
.lp-opts { gap: 6px; }
.lp-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 6px; max-height: 260px; overflow-y: auto; }
.lp-it { display: flex; flex-direction: column; align-items: center; gap: 4px; padding: 6px; border: 1px solid var(--line); border-radius: var(--r-md); background: var(--surface-2); cursor: pointer; min-width: 0; font-size: var(--fs-12); color: var(--text-2); }
.lp-it.on { border-color: var(--accent); }
.lp-it img { width: 96px; height: 48px; object-fit: contain; border-radius: var(--r-sm); background: var(--text-3); } /* 中灰底，白字台标也看得清 */
</style>
