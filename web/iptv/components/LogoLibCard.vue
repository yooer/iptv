<template>
  <Card :title="mt('ll.title')" sub="仅保留在线台标包（自动通过 CF 优选节点从 GitHub 同步）" icon="grid" flush collapsible collapse-key="iptv.set.logos">
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <b>{{ mt('ll.cloud') }}</b>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ll.cloud_hint') }}</span></div>
          <div v-if="d.cloud.on" class="help">
            <StatusDot v-if="d.cloud.count" level="ok">{{ mt('ll.cloud_state', { v: d.cloud.version, n: d.cloud.count, size: bytes(d.cloud.size) }) }}</StatusDot>
            <StatusDot v-else-if="!d.cloud.checked" level="warn">{{ mt('ll.cloud_wait') }}</StatusDot>
            <span v-if="d.cloud.error" class="warn-t">{{ mt('ll.cloud_err', { e: errText({ code: d.cloud.code, message: d.cloud.error }) }) }}</span>
            <span v-else-if="d.cloud.checked" class="faint">{{ mt('ll.cloud_checked', { t: datetime(d.cloud.checked) }) }}</span>
          </div>
        </div>
        <div class="ctl">
          <button v-if="d.cloud.on" type="button" class="btn sm" :disabled="busy" @click="cloudRefresh">{{ mt('ll.cloud_refresh') }}</button>
          <ConfirmSwitch id="iptv-ll-cloud" :model-value="d.cloud.on" :label="mt('ll.cloud')" :off-message="mt('ll.cloud_off_confirm')" :action="setCloud" />
        </div>
      </div>
    </div>
    <Note v-if="error" kind="err" class="ll-err">{{ error }}</Note>
  </Card>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { Card, ConfirmSwitch, Icon, Note, StatusDot, bytes, datetime, errText, moduleApi, moduleT, toast } from '@zq/sdk'

const mt = moduleT('iptv')
const api = moduleApi('iptv')

const d = ref({ cloud: {} })
const busy = ref(false)
const error = ref('')

async function load() {
  try {
    d.value = await api.get('/logos')
  } catch { /* 忽略 */ }
}
onMounted(load)

async function setCloud(on) {
  error.value = ''
  try {
    await api.put('/logos/cloud', { on })
    toast(on ? mt('ll.cloud_on') : mt('ll.cloud_off'))
  } catch (e) {
    error.value = errText(e)
    throw e
  } finally {
    load()
  }
}

async function cloudRefresh() {
  busy.value = true
  error.value = ''
  try {
    await api.post('/logos/cloud/refresh')
    toast(mt('ll.cloud_checking'))
  } catch (e) {
    error.value = errText(e)
  } finally {
    busy.value = false
    load()
  }
}
</script>

<style scoped>
.ll-err { margin: 12px 18px; }
</style>
