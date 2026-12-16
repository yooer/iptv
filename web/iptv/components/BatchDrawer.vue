<template>
  <!-- 批量修改：只改选了的项，“不修改”的保持原样 -->
  <Drawer :open="open" icon="edit" :title="mt('ch.batch_title', { n: ids.length })" :sub="mt('ch.batch_hint')" @close="emit('close')">
    <div class="form">
      <div class="fld">
        <label for="bt-group">{{ mt('ch.group') }}</label>
        <select id="bt-group" v-model="f.group" class="sel">
          <option value="">{{ mt('ch.no_change') }}</option>
          <option value="-">{{ mt('grp.none') }}</option>
          <option v-for="g in groups" :key="g" :value="g">{{ g }}</option>
          <option :value="NEW_GROUP">{{ mt('grp.new_option') }}</option>
        </select>
        <input v-if="f.group === NEW_GROUP" id="bt-newgroup" v-model.trim="newGroup" class="inp grp-new" maxlength="32" :placeholder="mt('grp.new_ph')" :aria-label="mt('grp.new_ph')" />
      </div>
      <div v-for="k in ['enabled', 'listed', 'run', 'fix', 'loop', 'multicast', 'direct']" :key="k" class="fld">
        <label>{{ k === 'multicast' ? mt('mc.enable') : mt('ch.' + k) }}</label>
        <Seg v-model="f[k]" size="sm" :options="[{ value: '', label: mt('ch.no_change') }, ...(k === 'run'
          ? [{ value: 'ondemand', label: mt('run.ondemand') }, { value: 'always', label: mt('run.always') }]
          : [{ value: 'on', label: mt('ch.on') }, { value: 'off', label: mt('ch.off') }])]" />
      </div>
      <!-- 回放（用户 2026-12-09）：改成运营商回看用默认模板、填的天数 -->
      <div class="fld">
        <label>{{ mt('rp.bat_label') }}</label>
        <Seg v-model="f.replay" size="sm" :options="[{ value: '-', label: mt('ch.no_change') }, { value: '', label: mt('rp.mode_off') },
          { value: 'record', label: mt('rp.mode_record') }, { value: 'operator', label: mt('rp.mode_operator') }]" />
      </div>
      <div v-if="f.replay === 'operator'" class="fld">
        <label for="bt-rpdays">{{ mt('rp.days') }}</label>
        <label class="unit-inp"><input id="bt-rpdays" v-model.number="f.replay_days" type="number" min="1" max="30" class="inp num" placeholder="3" /><em>{{ mt('unit.day') }}</em></label>
      </div>
      <!-- 节目源线路：组播源和单播源分开设，各自只改对应类型的源（主源、备用源一起），视频文件不动 -->
      <div class="fld">
        <label for="bt-mcbind">{{ mt('bat.mc_bind') }}</label>
        <select id="bt-mcbind" v-model="f.mc_bind" class="sel" :disabled="!uplinkDevs.length">
          <option value="">{{ mt('ch.no_change') }}</option>
          <option v-for="d in uplinkDevs" :key="d" :value="'if:' + d">{{ mt('ch.bind_uplink_of', { dev: d }) }}</option>
        </select>
        <div class="help">{{ uplinkDevs.length ? mt('bat.mc_bind_hint') : mt('bat.no_uplink') }}</div>
      </div>
      <div class="fld">
        <label for="bt-unibind">{{ mt('bat.uni_bind') }}</label>
        <select id="bt-unibind" v-model="f.uni_bind" class="sel">
          <option value="-">{{ mt('ch.no_change') }}</option>
          <option value="">{{ mt('ch.bind_auto') }}</option>
          <option v-for="w in wans" :key="w.name" :value="'wan:' + w.name">{{ w.label }}</option>
          <option v-for="d in uplinkDevs" :key="d" :value="'if:' + d">{{ mt('ch.bind_uplink_of', { dev: d }) }}</option>
        </select>
        <div class="help">{{ mt('bat.uni_bind_hint') }}</div>
      </div>
      <Note v-if="error" kind="bad">{{ error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="emit('close')">{{ t('common.cancel') }}</button>
      <!-- 关闭采集、关闭组播会让正在看的机顶盒断流：二次确认（和列表里的“停用”一样） -->
      <ConfirmButton v-if="riskText" btn-class="btn pri" :disabled="busy" :message="riskText" :action="save">{{ t('common.save') }}</ConfirmButton>
      <button v-else type="button" class="btn pri" :class="{ busy }" :disabled="busy" @click="save">{{ t('common.save') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { ConfirmButton, Drawer, Note, Seg, errText, moduleApi, moduleT, t, toast } from '@zq/sdk'
import { NEW_GROUP, ensureGroup } from '../common.js'

// uplinkDevs：组播上联接口（eth3、eth3.85）；wans：外网 [{name, label}]
const props = defineProps({ open: Boolean, ids: Array, groups: Array, uplinkDevs: { type: Array, default: () => [] }, wans: { type: Array, default: () => [] } })
const emit = defineEmits(['close', 'saved'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')
const blank = () => ({ group: '', enabled: '', listed: '', run: '', fix: '', loop: '', multicast: '', direct: '', mc_bind: '', uni_bind: '-', replay: '-', replay_days: 3 })
const f = reactive(blank())
const busy = ref(false)
const error = ref('')
const newGroup = ref('')
const riskText = computed(() => [f.enabled === 'off' && mt('bat.off_confirm', { n: props.ids.length }),
  f.multicast === 'off' && mt('bat.mc_off_confirm', { n: props.ids.length }),
  f.direct === 'on' && mt('bat.direct_confirm', { n: props.ids.length }),
  f.replay === 'operator' && mt('rp.bat_confirm_operator', { days: f.replay_days || 3 })].filter(Boolean).join(' '))
watch(() => props.open, (o) => { if (o) { Object.assign(f, blank()); newGroup.value = ''; error.value = '' } })

async function save() {
  const body = { ids: [...props.ids] }
  if (f.group === NEW_GROUP && !newGroup.value) { error.value = mt('grp.new_required'); return }
  if (f.group) body.group = f.group === '-' ? '' : f.group === NEW_GROUP ? newGroup.value : f.group
  for (const k of ['enabled', 'fix', 'loop', 'multicast', 'direct']) if (f[k]) body[k] = f[k] === 'on'
  if (f.listed) body.unlisted = f.listed === 'off' // 显示在频道列表：关 = unlisted
  if (f.run) body.run = f.run
  if (f.mc_bind) body.mc_bind = f.mc_bind
  if (f.uni_bind !== '-') body.uni_bind = f.uni_bind // 空 = 按路由表自动
  if (f.replay !== '-') { body.replay = f.replay; body.replay_days = f.replay === 'operator' ? f.replay_days || 3 : 0 }
  busy.value = true
  error.value = ''
  try {
    await ensureGroup(api, body.group, props.groups)
    const r = await api.post('/channels/batch', body)
    toast(r?.dropped ? mt('bat.direct_done', { n: r.changed, m: r.dropped }) : mt('ch.saved'))
    emit('saved')
    emit('close')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
</script>

<style scoped>
.grp-new { margin-top: 6px; }
</style>
