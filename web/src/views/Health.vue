<template>
  <!-- 健康检测：定时检测本机服务，连续无响应时只重启对应服务 -->
  <PageHeader :title="$t('menu.health')" :hint="$t('health.page_hint')">
    <template #actions>
      <button type="button" class="btn" :class="{ busy: checking }" @click="checkNow"><Icon name="refresh" :size="14" />{{ checking ? $t('health.checking') : $t('health.check_now') }}</button>
    </template>
  </PageHeader>

  <div class="card">
    <div class="card-h">
      <div><h3><Icon name="heart-pulse" :size="16" />{{ $t('health.enable') }}</h3><p>{{ $t('health.hint') }}</p></div>
      <div class="hd-r"><Switch v-model="f.enabled" :label="$t('health.enable')" /></div>
    </div>
    <div v-if="f.enabled" class="srows">
      <div v-for="x in NUMS" :key="x.k" class="srow">
        <div class="sl">
          <label :for="'hc-' + x.k">{{ $t('health.' + x.k + '_l') }}</label>
          <div class="hint faint">{{ $t('health.range', { min: x.min, max: x.max }) }}</div>
          <div v-if="bad[x.k]" class="err-t">{{ x.k === 'timeout' && f.timeout >= f.interval ? $t('health.timeout_bad') : $t('health.range_bad', { min: x.min, max: x.max }) }}</div>
        </div>
        <div class="ctl">
          <label class="unit-inp" :class="{ err: bad[x.k] }"><input :id="'hc-' + x.k" v-model.number="f[x.k]" type="number" :min="x.min" :max="x.max" class="num" /><em>{{ $t(x.unit) }}</em></label>
        </div>
      </div>
    </div>
  </div>
  <Note v-if="error" kind="bad" class="hc-gap">{{ error }}</Note>

  <div class="card">
    <div class="card-h"><div><h3><Icon name="stethoscope" :size="16" />{{ $t('health.states') }}</h3><p>{{ $t('health.check_hint') }}</p></div></div>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead><tr><th>{{ $t('health.item') }}</th><th>{{ $t('health.status') }}</th><th class="hide-sm">{{ $t('health.last_check') }}</th><th class="r hide-sm">{{ $t('health.restarts') }}</th><th class="hide-md hide-sm">{{ $t('health.last_restart') }}</th><th class="r">{{ $t('health.item_on') }}</th></tr></thead>
        <tbody>
          <tr v-for="s in states" :key="s.name" :class="{ 'zq-row-off': !s.enabled, 'zq-row-fault': s.enabled && s.last_check && !s.ok }">
            <td><b>{{ $t('health.item_' + s.name) }}</b></td>
            <td class="wrap">
              <StatusDot v-if="s.available === false" level="off">{{ $t('health.not_installed') }}</StatusDot>
              <StatusDot v-else-if="!s.enabled" level="off">{{ $t('health.item_off') }}</StatusDot>
              <StatusDot v-else-if="!s.last_check" level="off">{{ $t('health.not_checked') }}</StatusDot>
              <StatusDot v-else-if="s.ok" level="ok">{{ $t('health.ok') }}</StatusDot>
              <StatusDot v-else level="fault">{{ s.error }} · {{ $t('health.fails', { n: s.fails }) }}</StatusDot>
            </td>
            <td class="num hide-sm">{{ s.last_check ? datetime(s.last_check) : '-' }}</td>
            <td class="r num hide-sm">{{ s.restarts || 0 }}</td>
            <td class="num hide-md hide-sm">{{ s.last_restart ? datetime(s.last_restart) : '-' }}</td>
            <td class="r"><ConfirmSwitch v-if="s.available !== false" :model-value="!(saved.off || []).includes(s.name)" :label="$t('health.item_' + s.name)"
              :off-message="$t('health.item_off_confirm', { name: $t('health.item_' + s.name) })" :action="(v) => toggleItem(s.name, v)" /></td>
          </tr>
          <tr v-if="loaded && !states.length"><td colspan="6"><Empty small icon="stethoscope" /></td></tr>
        </tbody>
      </table>
    </div>
  </div>

  <SaveBar :dirty="dirty" :busy="busy" :disabled="anyBad" @reset="reset">
    <template #save>
      <ConfirmButton v-if="saved.enabled && !f.enabled" btn-class="btn pri" :disabled="!dirty || busy" :message="$t('health.off_confirm')" :action="save">{{ $t('common.save') }}</ConfirmButton>
      <button v-else type="button" class="btn pri" :class="{ busy }" :disabled="!dirty || busy || anyBad" @click="save">{{ $t('common.save') }}</button>
    </template>
  </SaveBar>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { usePoll } from '../poll'
import { get, post, put } from '../api'
import { errText, t } from '../i18n'
import { datetime } from '../format'
import { toast } from '../toast'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import SaveBar from '../components/SaveBar.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import { useDirty } from '../dirty'

// 三个数字设置：检测间隔、超时、连续无响应次数（范围与后端一致）
const NUMS = [
  { k: 'interval', min: 10, max: 300, unit: 'health.unit_s' },
  { k: 'timeout', min: 1, max: 30, unit: 'health.unit_s' },
  { k: 'failures', min: 2, max: 10, unit: 'health.unit_times' },
]
const f = reactive({ enabled: false, interval: 30, timeout: 5, failures: 3 })
// 单项开关（off）马上保存，不算在保存栏的改动里
const { dirty, mark, reset } = useDirty(() => f)
const saved = ref({})
const states = ref([])
const loaded = ref(false)
const error = ref('')
const busy = ref(false)

async function load(withSettings) {
  try {
    const d = await get('/system/health')
    states.value = d.states
    loaded.value = true
    if (withSettings) {
      const { enabled, interval, timeout, failures } = d.settings
      Object.assign(f, { enabled, interval, timeout, failures })
      saved.value = { ...d.settings, off: [...(d.settings.off || [])] }
      mark()
    }
  } catch (e) { error.value = errText(e) }
}
onMounted(() => load(true))
usePoll(() => load(false), 10000, { immediate: false }) // 统一轮询：页面隐藏时暂停

const int = (v, a, b) => Number.isInteger(v) && v >= a && v <= b
const bad = computed(() => ({ interval: !int(f.interval, 10, 300), timeout: !int(f.timeout, 1, 30) || f.timeout >= f.interval, failures: !int(f.failures, 2, 10) }))
const anyBad = computed(() => f.enabled && Object.values(bad.value).some(Boolean))
async function save() {
  if (anyBad.value) return
  error.value = ''
  busy.value = true
  try { await put('/system/health', { ...f, off: saved.value.off || [] }); toast(t('common.saved')); await load(true) } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

// 单项开关：马上保存（只改这一项，其他设置用已保存的值，保存栏里没保存的改动不受影响）
async function toggleItem(name, on) {
  const off = (saved.value.off || []).filter((n) => n !== name)
  if (!on) off.push(name)
  try {
    await put('/system/health', { ...saved.value, off })
    saved.value = { ...saved.value, off }
    load(false)
  } catch (e) { error.value = errText(e); throw e }
}
// 立即检测：只更新状态，不会重启服务
const checking = ref(false)
async function checkNow() {
  checking.value = true
  try { states.value = (await post('/system/health/check')).states } catch (e) { error.value = errText(e) } finally { checking.value = false }
}
</script>

<style scoped>
.hc-gap { margin-top: var(--sp-4); }
</style>
