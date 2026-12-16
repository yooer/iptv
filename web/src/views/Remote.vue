<template>
  <!-- 远程访问（需求文档 4.2）：Web 管理与 SSH 状态、外网管理端口、证书、外网白名单、失败封禁、访问日志、防误锁定回退 -->
  <PageHeader :title="$t('menu.remote')" :hint="$t('remote.page_hint')" />
  <Note v-if="pendingLeft > 0" kind="warn" class="rm-pending">
    {{ $t('remote.pending', { n: pendingLeft }) }}
    <template #actions>
      <div class="btns">
        <button type="button" class="btn sm" @click="cancel">{{ $t('remote.revert_now') }}</button>
        <button type="button" class="btn pri sm" @click="confirm">{{ $t('remote.keep') }}</button>
      </div>
    </template>
  </Note>

  <!-- IPTV 服务器模式（决定 2026-12-09）：管理页面只给管理口所在网段，另外可以加白名单（跨网段的办公电脑）；全能网关不显示 -->
  <Card v-if="iptvServer" :title="$t('remote.mgmt_title')" icon="lock" :sub="$t('remote.mgmt_hint')" flush>
    <div class="srows">
      <div class="srow top">
        <div class="sl">
          <label for="rm-mgmt">{{ $t('remote.mgmt_allow') }}</label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('remote.mgmt_allow_hint') }}</span></div>
        </div>
        <div class="ctl rm-allow"><TagInput id="rm-mgmt" v-model="mgmtAllow" free mono :max="64" :validate="mgmtCheck" :placeholder="$t('remote.allow_ph2')" /></div>
      </div>
    </div>
  </Card>

  <!-- 外网管理：端口、允许的来源（白名单）；关闭时端口、白名单、防暴力破解都不起作用，收起不显示 -->
  <Card :title="$t('remote.wan_mgmt')" icon="world" :sub="$t('remote.wan_hint')" collapsible collapse-key="sys.remote.wan" flush>
    <template #actions><Switch v-model="f.wan_enabled" :label="$t('remote.wan_enable')">{{ f.wan_enabled ? $t('remote.on2') : $t('remote.off2') }}</Switch></template>
    <div v-if="f.wan_enabled" class="srows">
      <div class="srow">
        <div class="sl">
          <label for="rm-port">{{ $t('remote.wan_port2') }}</label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('remote.port_hint') }}</span></div>
          <div v-if="portErr" class="err-t">{{ $t('remote.port_bad') }}</div>
        </div>
        <div class="ctl"><input id="rm-port" v-model.number="f.wan_port" type="number" min="1024" max="65535" class="inp num rm-port" :class="{ err: portErr }" :aria-invalid="portErr" /></div>
      </div>
      <div class="srow top">
        <div class="sl">
          <label for="rm-allow">{{ $t('remote.allow2') }}</label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('remote.allow_hint2') }}</span></div>
          <div v-if="!allow.length" class="hint warn-t">{{ $t('remote.allow_empty') }}</div>
        </div>
        <div class="ctl rm-allow"><TagInput id="rm-allow" v-model="allow" free mono :max="64" :validate="allowCheck" :placeholder="$t('remote.allow_ph2')" /></div>
      </div>
    </div>
    <div v-else class="card-b"><span class="faint">{{ $t('remote.wan_off_hint') }}</span></div>
  </Card>

  <!-- 云平台远程访问（第四期）：允许 / 不允许（立即生效，不走保存栏）、长连接状态、正在通过云平台访问的会话（代理 / 直连，可断开） -->
  <Card v-if="cloud.loaded" :title="$t('remote.cloud_title')" icon="cloud" :sub="$t('remote.cloud_hint')" collapsible collapse-key="sys.remote.cloud">
    <template #actions>
      <ConfirmSwitch :model-value="cloud.enabled" :label="$t('remote.cloud_allow')" :off-message="$t('remote.cloud_off_confirm')" :action="setCloud">{{ $t('remote.cloud_allow') }}</ConfirmSwitch>
    </template>
    <KV label-width="120px" :items="[[$t('remote.cloud_state'), '', 'state'], cloud.wan_until ? [$t('remote.cloud_wan_until'), '', 'wan'] : null]">
      <template #state>
        <StatusDot v-if="!cloud.enabled" level="off">{{ $t('remote.cloud_off') }}</StatusDot>
        <StatusDot v-else-if="cloud.connected" level="ok" pulse>{{ $t('remote.cloud_connected') }}</StatusDot>
        <StatusDot v-else level="warn">{{ $t('remote.cloud_disconnected') }}</StatusDot>
        <span v-if="cloud.enabled" class="faint"> · {{ cloudStateText }}</span>
      </template>
      <template #wan><span :title="datetime(cloud.wan_until)">{{ $t('remote.cloud_wan_left', { t: datetime(cloud.wan_until) }) }}</span></template>
    </KV>
  </Card>
  <ZqList v-if="cloud.loaded" :title="$t('remote.cloud_sessions')" icon="users" collapsible collapse-key="sys.remote.cloud_sessions" :rows="cloud.sessions" row-key="id" :columns="cloudCols"
    :selectable="false" :searchable="false" :exportable="false" :empty-text="$t('remote.cloud_no_sessions')" empty-icon="cloud">
    <template #cell-actor="{ row }">{{ row.actor }} <Badge v-if="row.id === cloud.current" kind="acc">{{ $t('remote.cloud_current') }}</Badge></template>
    <template #cell-mode="{ row }">
      <span>{{ $t(row.mode === 'direct' ? 'remote.cloud_mode_direct' : 'remote.cloud_mode_proxy') }}</span>
      <span v-if="row.mode === 'direct' && row.until" class="faint" :title="datetime(row.until)"> · {{ $t('remote.cloud_direct_until', { port: row.port, t: datetime(row.until) }) }}</span>
    </template>
    <template #ops="{ row }">
      <ConfirmButton btn-class="btn link" :title="$t('remote.cloud_kill')" :message="row.id === cloud.current ? $t('remote.cloud_kill_self') : $t('remote.cloud_kill_confirm', { actor: row.actor, ip: row.ip })"
        :action="() => killCloud(row.id)"><Icon name="x" :size="14" /><span class="t">{{ $t('remote.cloud_kill') }}</span></ConfirmButton>
    </template>
  </ZqList>

  <!-- 技术支持远程维护（云平台远程命令行，决定 2026-11-19）：开关立即生效（不走保存栏）、进行中的会话（可断开）；会话每 10 秒刷新 -->
  <Card v-if="sup.loaded" :title="$t('remote.sup_title')" icon="terminal" :sub="$t('remote.sup_hint')" collapsible collapse-key="sys.remote.support">
    <template #actions>
      <ConfirmSwitch :model-value="sup.enabled" :label="$t('remote.sup_allow')" :off-message="$t('remote.sup_off_confirm')" :action="setSupport">{{ $t('remote.sup_allow') }}</ConfirmSwitch>
    </template>
  </Card>
  <ZqList v-if="sup.loaded" :title="$t('remote.sup_sessions')" icon="terminal" collapsible collapse-key="sys.remote.support_sessions" :rows="sup.sessions" row-key="id" :columns="supCols"
    :selectable="false" :searchable="false" :exportable="false" :empty-text="$t('remote.sup_no_sessions')" empty-icon="terminal">
    <template #ops="{ row }">
      <ConfirmButton btn-class="btn link" :title="$t('remote.sup_kill')" :message="$t('remote.sup_kill_confirm', { admin: row.admin })"
        :action="() => killSupport(row.id)"><Icon name="x" :size="14" /><span class="t">{{ $t('remote.sup_kill') }}</span></ConfirmButton>
    </template>
  </ZqList>

  <!-- 防暴力破解（只针对外网管理端口） -->
  <Card v-if="f.wan_enabled" :title="$t('remote.ban2')" icon="shield-lock" :sub="$t('remote.ban_hint')" collapsible collapse-key="sys.remote.ban" flush>
    <template #actions><Switch v-model="f.ban.enabled" :label="$t('remote.ban2')" /></template>
    <div v-if="f.ban.enabled" class="srows">
      <div v-for="x in BAN" :key="x.k" class="srow">
        <div class="sl">
          <label :for="'rm-' + x.k">{{ $t('remote.ban2_' + x.k) }}</label>
          <div v-if="x.k === 'max_fails'" class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('remote.ban_fails_hint') }}</span></div>
          <div v-if="banErr(x)" class="err-t">{{ $t('remote.ban_bad', { min: x.min, max: x.max }) }}</div>
        </div>
        <div class="ctl">
          <label class="unit-inp" :class="{ err: banErr(x) }"><input :id="'rm-' + x.k" v-model.number="f.ban[x.k]" type="number" :min="x.min" :max="x.max" class="num" /><em>{{ $t(x.unit) }}</em></label>
        </div>
      </div>
    </div>
  </Card>

  <!-- 被封禁的地址：封禁时间、剩余、失败次数、解除 -->
  <ZqList :title="$t('remote.bans2')" icon="shield-bolt" collapsible collapse-key="sys.remote.bans" :rows="d.bans" row-key="ip" :columns="banCols" :selectable="false" :searchable="false" :exportable="false"
    :empty-text="$t('remote.no_bans')" empty-icon="shield-lock">
    <template #ops="{ row }">
      <ConfirmButton btn-class="btn link" :danger="false" :title="$t('remote.unban2')" :message="$t('remote.unban_confirm', { ip: row.ip })" :action="() => unban(row.ip)"><Icon name="x" :size="14" /><span class="t">{{ $t('remote.unban2') }}</span></ConfirmButton>
    </template>
  </ZqList>

  <!-- 证书 -->
  <!-- 证书：改主机名不换证书；LAN 地址变化后下次启动自动重新生成；可手动重新生成（浏览器需要重新信任） -->
  <Card :title="$t('remote.cert2')" icon="lock" :sub="$t('remote.cert_sub')" collapsible collapse-key="sys.remote.cert">
    <template #actions>
      <ConfirmButton v-if="d.cert.custom" btn-class="btn" :message="$t('remote.cert_reset_confirm')" :action="resetCert">{{ $t('remote.cert_reset') }}</ConfirmButton>
      <ConfirmButton v-else-if="d.cert.subject" btn-class="btn" :danger="false" :title="$t('remote.cert_regen')" :ok-text="$t('remote.cert_regen')"
        :message="$t('remote.cert_regen_confirm')" :action="regenCert"><Icon name="refresh" :size="14" />{{ $t('remote.cert_regen') }}</ConfirmButton>
      <button type="button" class="btn" @click="openCert"><Icon name="upload" :size="14" />{{ $t('remote.cert_upload') }}</button>
    </template>
    <KV grid :items="[
      [$t('remote.cert_now'), d.cert.custom ? $t('remote.cert_custom') : $t('remote.cert_self')], [$t('remote.cert_subject'), d.cert.subject],
      [$t('remote.cert_until'), '', 'until'], [$t('remote.cert_issuer'), d.cert.issuer], [$t('remote.cert_names'), '', 'names'],
    ]">
      <template #until><span :class="{ 'danger-t': expiring }" :title="d.cert.not_before ? `${datetime(d.cert.not_before)} – ${datetime(d.cert.not_after)}` : ''">{{ d.cert.not_after ? dateLeft(d.cert.not_after) : '—' }}</span></template>
      <template #names><span class="mono">{{ (d.cert.names || []).join('、') || '—' }}</span></template>
    </KV>
  </Card>

  <!-- 服务状态（Web、SSH、维护密钥）、内网 SSH、外网访问记录：效果图没有，保留在后面 -->
  <Card :title="$t('remote.status')" icon="remote" :sub="$t('remote.ssh_hint')" collapsible collapse-key="sys.remote.status">
    <KV label-width="120px" :items="[
      [$t('remote.web_lan'), '', 'lan'], [$t('remote.web_wan'), '', 'wan'], [$t('remote.ssh'), '', 'ssh'], [$t('remote.keys'), '', 'keys'], ['Telnet', $t('remote.no_telnet')],
    ]">
      <template #lan><StatusDot level="ok" pulse>{{ $t('remote.running') }}</StatusDot> <span class="mono">https://{{ host }}</span>（443）</template>
      <template #wan>
        <StatusDot v-if="d.settings.wan_enabled" level="warn">{{ $t('remote.wan_on', { port: d.settings.wan_port }) }}</StatusDot>
        <StatusDot v-else level="off">{{ $t('remote.off') }}</StatusDot>
      </template>
      <template #ssh>
        <StatusDot :level="d.ssh.running ? 'ok' : 'off'" :pulse="!!d.ssh.running">{{ d.ssh.running ? $t('remote.running') : $t('remote.stopped') }}</StatusDot>
        <span class="faint"> · {{ $t('remote.listen_' + (d.ssh.listen === 'loopback' ? 'local' : 'lan')) }}<template v-if="!d.ssh.password"> · {{ $t('remote.key_only') }}</template></span>
      </template>
      <template #keys>
        <div v-for="k in d.ssh.keys" :key="k.fingerprint"><Badge kind="acc">{{ k.type }}</Badge> <span class="mono">{{ k.fingerprint }}</span> <span class="faint">{{ k.comment }}</span></div>
        <span v-if="!d.ssh.keys.length" class="faint">{{ $t('remote.no_keys') }}</span>
      </template>
    </KV>
  </Card>

  <Card :title="$t('remote.lan_ssh')" icon="terminal" collapsible collapse-key="sys.remote.ssh" flush>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('remote.lan_ssh') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('remote.lan_ssh_hint') }}</span></div></div>
        <div class="ctl"><Switch v-model="f.lan_ssh" :label="$t('remote.lan_ssh')" /></div>
      </div>
      <div v-if="error" class="srow"><Note kind="bad" class="grow">{{ error }}</Note></div>
    </div>
  </Card>

  <ZqList :title="$t('remote.access')" icon="user-clock" collapsible collapse-key="sys.remote.access" :collapsed="true" :rows="d.access" row-key="id" :columns="accCols" :selectable="false" :searchable="false"
    :page-size="10" store-key="remote.access" :empty-text="$t('remote.no_access')" empty-icon="user-clock">
    <template #cell-event="{ row }"><StatusDot :level="row.event === 'login' ? 'ok' : 'fault'">{{ $t('remote.ev_' + row.event) }}</StatusDot></template>
  </ZqList>

  <SaveBar :dirty="dirty" @reset="apply">
    <template #save>
      <ConfirmButton btn-class="btn pri" :danger="false" :disabled="!dirty || pendingLeft > 0" :message="$t('remote.save_confirm')" :action="save">{{ $t('common.save') }}</ConfirmButton>
    </template>
  </SaveBar>

  <Drawer :open="cert.open" icon="lock" :title="$t('remote.cert_upload')" :sub="$t('remote.cert_hint')" size="wide" @close="cert.open = false">
    <div class="form">
      <div class="fld">
        <label class="req" for="rm-cert">{{ $t('remote.cert_pem') }}</label>
        <textarea id="rm-cert" v-model="cert.cert" rows="9" class="inp mono" spellcheck="false" placeholder="-----BEGIN CERTIFICATE-----" />
      </div>
      <div class="fld">
        <label class="req" for="rm-key">{{ $t('remote.key_pem') }}</label>
        <textarea id="rm-key" v-model="cert.key" rows="7" class="inp mono" spellcheck="false" placeholder="-----BEGIN PRIVATE KEY-----" />
      </div>
      <Note v-if="cert.error" kind="bad">{{ cert.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="cert.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: cert.busy }" :disabled="!cert.cert.trim() || !cert.key.trim()" @click="uploadCert">{{ $t('remote.cert_upload') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { usePoll } from '../poll'
import { del, get, post, put } from '../api'
import { errText, t } from '../i18n'
import { bytes, dateLeft, datetime, durationText, relTime } from '../format'
import { toast, toastError } from '../toast'
import { isCIDR, isIPv4 } from '../validate'
import { isIPTVServer } from '../session'
import Card from '../components/Card.vue'
import Icon from '../components/Icon.vue'
import TagInput from '../components/TagInput.vue'
import ZqList from '../components/ZqList.vue'
import Badge from '../components/Badge.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Drawer from '../components/Drawer.vue'
import KV from '../components/KV.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import SaveBar from '../components/SaveBar.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import { useDirty } from '../dirty'

// 失败封禁的三个数字：时间窗口、失败次数、封禁时长（范围与后端一致）
const BAN = [
  { k: 'max_fails', min: 3, max: 20, unit: 'remote.unit_times' },
  { k: 'window', min: 1, max: 60, unit: 'remote.unit_min' },
  { k: 'minutes', min: 1, max: 1440, unit: 'remote.unit_min' },
]
const host = location.hostname
const d = reactive({ settings: { ban: {}, allow: [] }, ssh: { keys: [] }, cert: {}, bans: [], access: [], pending_until: 0 })
const f = reactive({ wan_enabled: false, wan_port: 8443, ban: { enabled: true, max_fails: 5, window: 10, minutes: 30 }, lan_ssh: false })
const allow = ref([])
const mgmtAllow = ref([]) // IPTV 服务器模式的管理页面白名单
const iptvServer = computed(() => isIPTVServer())
const { dirty, mark } = useDirty(() => ({ f, allow: allow.value, mgmt: mgmtAllow.value }))
const error = ref('')
const now = ref(Date.now())

// 云平台远程访问（固件没有云平台地址时接口返回 system.unavailable，整块不显示）；会话每 10 秒刷新
const cloud = reactive({ loaded: false, enabled: true, server: false, registered: false, connected: false, since: 0, error: '', sessions: [], wan_until: 0, current: '' })
async function loadCloud() {
  try { Object.assign(cloud, await get('/system/remote/cloud'), { loaded: true }) } catch { /* 不支持时不显示 */ }
}
onMounted(loadCloud)
usePoll(loadCloud, 10000, { immediate: false })
const cloudStateText = computed(() => {
  if (!cloud.server) return t('remote.cloud_no_server')
  if (!cloud.registered) return t('remote.cloud_unregistered')
  if (cloud.connected) return t('remote.cloud_since', { t: relTime(cloud.since) })
  if (cloud.error === 'unknown_device') return t('remote.cloud_unknown')
  return cloud.error ? t('remote.cloud_err', { e: cloud.error }) : ''
})
const cloudCols = computed(() => [
  { key: 'actor', label: t('remote.cloud_actor') },
  { key: 'mode', label: t('remote.cloud_mode') },
  { key: 'ip', label: 'IP', class: 'mono' },
  { key: 'started', label: t('remote.cloud_started'), class: 'num', hide: 'sm', format: (v) => relTime(v) },
  { key: 'last_active', label: t('remote.cloud_last'), class: 'num', hide: 'md', format: (v) => relTime(v) },
  { key: 'conns', label: t('remote.cloud_conns'), class: 'r num', hide: 'md' },
  { key: 'bytes_out', label: t('remote.cloud_traffic'), class: 'r num', hide: 'sm', format: (v, x) => `↓${bytes(x.bytes_out)} ↑${bytes(x.bytes_in)}` },
])
async function setCloud(on) {
  try { Object.assign(cloud, await put('/system/remote/cloud', { enabled: on })) } catch (e) { toastError(e); throw e }
}
async function killCloud(id) {
  try { await del('/system/remote/cloud/sessions/' + encodeURIComponent(id)); toast(t('remote.cloud_killed')); loadCloud() } catch (e) { toastError(e); loadCloud() }
}

// 技术支持远程维护（不是 OpenWrt 设备时接口返回 system.unavailable，整块不显示）
const sup = reactive({ loaded: false, enabled: true, sessions: [] })
async function loadSupport() {
  try { Object.assign(sup, await get('/system/remote/support'), { loaded: true }) } catch { /* 不支持时不显示 */ }
}
onMounted(loadSupport)
usePoll(loadSupport, 10000, { immediate: false })
const supCols = computed(() => [
  { key: 'admin', label: t('remote.sup_admin') },
  { key: 'session', label: t('remote.sup_session'), class: 'mono', hide: 'sm' },
  { key: 'started', label: t('remote.sup_started'), class: 'num', format: (v) => relTime(v) },
])
async function setSupport(on) {
  try { Object.assign(sup, await put('/system/remote/support', { enabled: on })) } catch (e) { toastError(e); throw e }
}
async function killSupport(id) {
  try { await del('/system/remote/support/sessions/' + encodeURIComponent(id)); toast(t('remote.sup_killed')); loadSupport() } catch (e) { toastError(e); loadSupport() }
}

async function load() {
  try {
    Object.assign(d, await get('/system/remote'))
    apply()
  } catch (e) { error.value = errText(e) }
}
// 把读取到的设置填回表单（加载后、撤销修改时）
function apply() {
  Object.assign(f, { wan_enabled: d.settings.wan_enabled, wan_port: d.settings.wan_port, ban: { ...d.settings.ban }, lan_ssh: d.settings.lan_ssh })
  allow.value = [...(d.settings.allow || [])]
  mgmtAllow.value = [...(d.settings.mgmt_allow || [])]
  mark()
}
onMounted(load)
// 倒计时每秒走一次（统一轮询，页面隐藏时暂停）；结束后重新读取（设置可能已经自动恢复）
usePoll(() => {
  now.value = Date.now()
  if (d.pending_until && d.pending_until * 1000 < now.value - 1500) { d.pending_until = 0; load() }
}, 1000, { immediate: false })

const pendingLeft = computed(() => (d.pending_until ? Math.max(0, Math.ceil(d.pending_until - now.value / 1000)) : 0))
const expiring = computed(() => d.cert.not_after && d.cert.not_after * 1000 - Date.now() < 30 * 86400000)
// 前端校验（后端还会再校验一次）：端口 1024–65535 且不是 8080 / 8081；白名单每项为 IPv4、网段或地址范围
const portErr = computed(() => f.wan_enabled && !(Number.isInteger(f.wan_port) && f.wan_port >= 1024 && f.wan_port <= 65535 && f.wan_port !== 8080 && f.wan_port !== 8081))
const isRange = (x) => /^[^-]+-[^-]+$/.test(x) && x.split('-').every((y) => isIPv4(y.trim()))
const allowCheck = (x) => (isIPv4(x) || isCIDR(x) || isRange(x) ? '' : t('errors.remote.bad_allow'))
const allowBad = computed(() => (f.wan_enabled ? allow.value.find((x) => allowCheck(x)) || '' : ''))
const allowList = () => allow.value
const mgmtCheck = (x) => (isIPv4(x) || isCIDR(x) || isRange(x) ? '' : t('errors.remote.bad_mgmt_allow'))
const mgmtBad = computed(() => mgmtAllow.value.find((x) => mgmtCheck(x)) || '')

// 被封禁的地址：封禁时间、剩余时间（按每秒的时钟走）、触发封禁时的失败次数
const banCols = computed(() => [
  { key: 'ip', label: 'IP', class: 'mono' },
  { key: 'since', label: t('remote.ban_at'), class: 'num', hide: 'sm', format: (v) => (v ? relTime(v) : '') },
  { key: 'left', label: t('remote.ban_left'), class: 'num', format: (v, b) => (b.until ? durationText(Math.max(60, Math.ceil((b.until - now.value / 1000) / 60) * 60)) : '') },
  { key: 'fails', label: t('remote.ban_fails2'), class: 'r num', hide: 'sm', format: (v) => (v ? String(v) : '') },
])
const accCols = computed(() => [
  { key: 'ts', label: t('remote.time'), class: 'num', format: (v) => relTime(v) },
  { key: 'ip', label: 'IP', class: 'mono' },
  { key: 'user', label: t('remote.user'), hide: 'md' },
  { key: 'event', label: t('remote.event'), csv: (e) => t('remote.ev_' + e.event) },
])
const banErr = (x) => { const v = f.ban[x.k]; return f.wan_enabled && f.ban.enabled && !(Number.isInteger(v) && v >= x.min && v <= x.max) }

async function save() {
  error.value = ''
  if (portErr.value || allowBad.value || mgmtBad.value || BAN.some(banErr)) return
  try {
    const r = await put('/system/remote', { ...f, allow: allowList(), mgmt_allow: mgmtAllow.value })
    d.pending_until = r.confirm_by
    toast(t('remote.applied'))
    load()
  } catch (e) { error.value = errText(e) }
}
async function confirm() {
  try { await post('/system/remote/confirm'); d.pending_until = 0; toast(t('common.saved')); load() } catch (e) { toastError(e); load() }
}
async function cancel() {
  try { await post('/system/remote/cancel'); d.pending_until = 0; load() } catch (e) { toastError(e); load() }
}
async function unban(ip) {
  try { await post('/system/remote/unban', { ip }); load() } catch (e) { toastError(e) }
}

const cert = reactive({ open: false, cert: '', key: '', error: '', busy: false })
function openCert() { Object.assign(cert, { open: true, cert: '', key: '', error: '' }) }
async function uploadCert() {
  cert.busy = true
  cert.error = ''
  try {
    const r = await post('/system/remote/cert', { cert: cert.cert, key: cert.key })
    cert.open = false
    d.pending_until = r.confirm_by
    toast(t('remote.cert_applied'))
    load()
  } catch (e) { cert.error = errText(e) } finally { cert.busy = false }
}
// 重新生成设备自签名证书：立即生效，60 秒内确认；浏览器要刷新页面并重新信任新证书
async function regenCert() {
  try {
    const r = await post('/system/remote/cert/regenerate')
    d.pending_until = r.confirm_by
    toast(t('remote.cert_regen_done'))
    load()
  } catch (e) { toastError(e) }
}
async function resetCert() {
  try { const r = await post('/system/remote/cert/reset'); d.pending_until = r.confirm_by; load() } catch (e) { toastError(e) }
}
</script>

<style scoped>
.rm-pending { margin-bottom: var(--sp-4); align-items: center; }
.rm-port { width: 120px; }
.rm-allow { flex: 1 1 320px; max-width: 460px; }
</style>
