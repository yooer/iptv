<template>
  <!-- 授权管理：基座和路由免费，只有收费模块授权（IPTV 终身、TR-069 按台数）。
       本机：机器码（复制）、导出授权信息、同步授权；折叠的“诊断信息”（授权状态、凭据编号、最近同步，售后排查用）。
       模块授权：每个收费模块一行，模块名和授权状态一行显示（IPTV 已授权（终身）；TR-069 已授权 200 台 · 已用 132），
       按台数的模块可“增加台数”，没授权的可“购买授权”（目前没有在线支付，联系服务商）。
       云平台绑定：绑定状态、设备名称；未绑定时扫码绑定（方式一）或填写云平台账号的绑定码 + 设备名称（方式二）。解绑只能在云平台做。
       激活模块授权：填写授权码。后台的联网校验（每 30 分钟和云平台同步一次）照常，页面上不显示这些细节。 -->
  <PageHeader :title="$t('menu.license')" :hint="$t('lic.page_hint3')" />
  <!-- 云端暂停收费模块（防克隆：同一机器码在两处续期，已报新的设备密钥，等服务商确认） -->
  <Note v-if="st.hold === 'fork'" kind="bad" class="lic-hold" :title="$t('lic.hold_fork_title')">{{ $t('lic.hold_fork') }}</Note>
  <!-- 换了硬件、系统盘变了（决定 2026-12-15 换硬件后设备自动认回）：云端已认回这台设备，收费模块等服务商确认是本机换硬件后恢复 -->
  <Note v-else-if="st.hold === 'hardware'" kind="warn" class="lic-hold" :title="$t('lic.hold_fork_title')">{{ $t('lic.hold_hardware') }}</Note>
  <!-- 云端不认这把设备密钥（重装系统后等云平台管理员接受新密钥）：授权和绑定都保留，接受后网关自动重新登记（头 1 小时每分钟重试一次），
       不用重新授权；管理员可点“立即重试”（同“同步授权”，POST /system/license/renew） -->
  <Note v-else-if="keyWait" kind="warn" class="lic-hold" :title="$t('lic.key_wait_title')">
    {{ $t('lic.key_wait') }}
    <template v-if="isAdmin" #actions>
      <button type="button" class="btn" :class="{ busy: renewing }" :disabled="st.busy || renewing" @click="renew">
        <Icon name="refresh" :size="14" /><span class="t">{{ renewing ? $t('lic.syncing') : $t('lic.retry_now') }}</span>
      </button>
    </template>
  </Note>
  <Card :title="$t('lic.local')" icon="license">
    <template #actions>
      <button type="button" class="btn" :disabled="!st.machine_code" @click="copyCode"><Icon name="copy" :size="14" /><span class="t">{{ $t('lic.copy_mc') }}</span></button>
      <button type="button" class="btn" :disabled="!st.machine_code" :title="$t('lic.export_hint2')" @click="exportInfo"><Icon name="download" :size="14" /><span class="t">{{ $t('lic.export') }}</span></button>
      <button v-if="isAdmin && st.activated" type="button" class="btn" :class="{ busy: renewing }" :disabled="st.busy" @click="renew">
        <Icon name="refresh" :size="14" /><span class="t">{{ renewing ? $t('lic.syncing') : $t('lic.sync') }}</span>
      </button>
    </template>
    <!-- 只有机器码时用普通两栏（概况方格在手机上固定两格，一项会空一格） -->
    <KV v-if="items.length > 1" grid :cols="items.length" :items="items">
      <template #mc><span class="mono">{{ st.machine_code || '-' }}</span></template>
    </KV>
    <KV v-else label-width="96px" :items="items">
      <template #mc><span class="mono">{{ st.machine_code || '-' }}</span></template>
    </KV>
  </Card>

  <!-- 诊断信息（默认折叠，售后排查用）：授权状态、授权凭据编号、最近同步 -->
  <Card :title="$t('lic.diag')" icon="info-circle" collapsible collapsed collapse-key="sys.lic.diag">
    <KV grid :items="diagItems">
      <template #state><StatusDot :level="stateDot[0]">{{ stateDot[1] }}</StatusDot></template>
      <template #lid><span class="mono">{{ st.lease_id || '—' }}</span></template>
      <template #sync>
        <span v-if="st.hold === 'fork' || st.hold === 'hardware'" class="danger-t">{{ $t('lic.hold_fork_title') }}</span>
        <span v-else-if="st.last_error && st.last_try >= (st.last_renew || 0)" class="danger-t" :title="datetime(st.last_try)">{{ relTime(st.last_try) }} · {{ errLabel(st.last_error) }}</span>
        <span v-else-if="st.last_renew" :title="datetime(st.last_renew)">{{ relTime(st.last_renew) }} · {{ $t('lic.sync_ok') }}</span>
        <span v-else class="faint">—</span>
      </template>
    </KV>
  </Card>

  <!-- 模块授权：已安装的收费模块（免费模块、系统模块不列）；授权了但没装的也列出来（状态“未安装”） -->
  <ZqList :title="$t('lic.modules_title')" :sub="$t('lic.modules_sub2')" icon="package" collapsible collapse-key="sys.lic.mods"
    :rows="modRows" row-key="name" :columns="modCols" :selectable="false" :searchable="false" :exportable="false" :empty-text="$t('lic.no_modules2')" empty-icon="package"
    @row-click="openMod">
    <template #cell-title="{ row }"><b>{{ row.title }}</b></template>
    <template #cell-auth="{ row }">
      <StatusDot :level="row.st[0]">{{ row.st[1] }}</StatusDot><span v-if="row.detail" class="faint">{{ row.detail }}</span>
    </template>
    <template #cell-version="{ row }"><span class="num">{{ row.version || '—' }}</span></template>
    <!-- 扩容 / 购买：按台数的模块“增加台数”；没授权的“购买授权”；终身授权的不需要 -->
    <template #ops="{ row }">
      <button v-if="row.buy" type="button" class="btn link" :title="row.buy === 'more' ? $t('lic.more_units') : $t('lic.buy')" @click.stop="openBuy(row)"><Icon name="plus" :size="14" /><span class="t">{{ row.buy === 'more' ? $t('lic.more_units') : $t('lic.buy') }}</span></button>
    </template>
  </ZqList>

  <!-- 云平台绑定：绑定状态、设备名称；未绑定时扫码绑定或填写绑定码。解绑只能在云平台做 -->
  <Card :title="$t('cloud.bind_title')" icon="cloud" collapsible collapse-key="sys.lic.cloud" flush>
    <div class="srows">
      <div class="srow">
        <KV label-width="96px" :items="[[$t('cloud.bind_state'), '', 'bs'], st.bound && [$t('cloud.device_name'), st.device_name]]">
          <template #bs><Badge :kind="st.bound ? 'ok' : ''">{{ st.bound ? $t('cloud.bound') : $t('cloud.unbound') }}</Badge></template>
        </KV>
      </div>
      <div v-if="st.bound" class="srow"><p class="hint">{{ $t('cloud.unbind_hint') }}</p></div>
      <template v-else>
        <div v-if="isAdmin && st.server" class="srow"><CloudBind :lic="st" page @bound="load" /></div>
        <template v-if="isAdmin">
          <div class="srow">
            <div class="sl">
              <label class="req" for="bind-code">{{ $t('cloud.bind_code2') }}</label>
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('cloud.bind_code_hint') }}</span></div>
              <div v-if="bTried && !bindCodeOK" class="err-t">{{ $t('errors.license.bad_bind_code') }}</div>
            </div>
            <div class="ctl">
              <input id="bind-code" v-model.trim="bForm.code" class="inp mono lic-code" :class="{ err: bTried && !bindCodeOK }" :aria-invalid="bTried && !bindCodeOK" maxlength="26" placeholder="XXXXX-XXXXX-XXXXX-XXXXX" autocomplete="off" />
            </div>
          </div>
          <div class="srow">
            <div class="sl">
              <label class="req" for="bind-name">{{ $t('cloud.device_name') }}</label>
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('cloud.device_name_hint') }}</span></div>
              <div v-if="bTried && !bindNameOK" class="err-t">{{ $t('errors.license.bad_name') }}</div>
            </div>
            <div class="ctl">
              <input id="bind-name" v-model="bForm.name" class="inp lic-name" :class="{ err: bTried && !bindNameOK }" :aria-invalid="bTried && !bindNameOK" maxlength="64" :placeholder="$t('cloud.device_name_ph')" @keyup.enter="bindCloud" />
              <button type="button" class="btn pri" :class="{ busy: binding }" :disabled="!st.server" @click="bindCloud">{{ binding ? $t('cloud.binding') : $t('cloud.bind_btn') }}</button>
            </div>
          </div>
          <div v-if="bindErr" class="srow"><Note kind="bad" class="grow">{{ bindErr }}</Note></div>
        </template>
        <div v-else class="srow"><p class="hint">{{ $t('cloud.ask_admin2') }}</p></div>
      </template>
    </div>
  </Card>

  <Card v-if="isAdmin" :title="$t('lic.activate_title2')" icon="key" collapsible collapse-key="sys.lic.act" flush>
    <div class="srows">
      <div v-if="loaded && !st.server" class="srow"><Note kind="warn" class="grow">{{ $t('lic.no_server2') }}</Note></div>
      <div class="srow">
        <div class="sl">
          <label class="req" for="lic-code">{{ $t('lic.code') }}</label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('lic.activate_hint3') }}</span></div>
          <div v-if="tried && !codeOK" class="err-t">{{ $t('errors.license.bad_code') }}</div>
        </div>
        <div class="ctl">
          <input id="lic-code" v-model.trim="code" class="inp mono lic-code" :class="{ err: tried && !codeOK }" :aria-invalid="tried && !codeOK" maxlength="48" placeholder="ZQ-XXXX-XXXX-XXXX" @keyup.enter="activate" />
          <button type="button" class="btn pri" :class="{ busy }" :disabled="!st.server" @click="activate">{{ busy ? $t('lic.activating') : $t('lic.activate') }}</button>
        </div>
      </div>
      <div v-if="error" class="srow"><Note kind="bad" class="grow">{{ error }}</Note></div>
    </div>
  </Card>

  <!-- 模块授权详情（只能按钮关闭） -->
  <Drawer :open="!!dm" icon="license" :title="dm?.title || ''" :sub="dm ? dm.st[1] + (dm.detail || '') : ''" @close="dm = null">
    <template v-if="dm">
      <DrawerSection :title="$t('lic.sec_overview')">
        <KV grid :items="[
          [$t('lic.col_module'), dm.title], [$t('lic.col_state'), '', 'st'],
          [$t('lic.unit'), dm.quotaUnit ? $t('lic.by_quota') : dm.until ? $t('lic.by_date') : $t('lic.by_life')],
          !dm.quotaUnit && dm.until && [$t('lic.expires_at'), datetime(dm.until)],
          dm.quotaUnit && [$t('lic.col_units'), dm.quota ? $t('lic.quota_n', { n: num(dm.quota) }) : $t('lic.unlimited_units')],
          dm.quotaUnit && dm.quota && [$t('lic.used'), '', 'used'],
          [$t('lic.col_version'), dm.version],
        ]">
          <template #st><StatusDot :level="dm.st[0]">{{ dm.st[1] }}</StatusDot></template>
          <template #used>
            <Meter v-if="dm.used != null" :value="dm.used" :max="dm.quota" :warn="90" :fault="100">{{ num(dm.used) }} / {{ num(dm.quota) }}</Meter>
            <span v-else class="faint">{{ $t('lic.quota_unreported', { n: num(dm.quota) }) }}</span>
          </template>
        </KV>
        <p v-if="dm.desc" class="hint lic-gap">{{ dm.desc }}</p>
        <p v-if="dm.quotaUnit" class="hint lic-gap">{{ $t('lic.quota_rule') }}</p>
        <Note v-if="dm.licensed && dm.quota && dm.used != null && dm.used >= dm.quota" kind="warn" class="lic-gap">{{ $t('lic.quota_full2') }}</Note>
      </DrawerSection>
      <DrawerSection :title="$t('lic.sec_detail')">
        <!-- 授权码（脱敏）、生效日期：旧版云端签发的没有这两项，不显示 -->
        <KV grid :items="[dm.code && [$t('lic.code'), '', 'code'], dm.starts && [$t('lic.starts'), datetime(dm.starts).slice(0, 10)],
          st.hotel && [$t('lic.hotel2'), st.hotel], [$t('lic.bound_mc'), '', 'mc']]">
          <template #mc><span class="mono">{{ st.machine_code }}</span></template>
          <template #code><span class="mono">{{ dm.code }}</span></template>
        </KV>
        <p class="hint lic-gap">{{ $t('lic.detail_hint2') }}</p>
      </DrawerSection>
    </template>
    <template #footer>
      <button type="button" class="btn ghost" @click="dm = null">{{ $t('common.close') }}</button>
      <button v-if="dm?.buy" type="button" class="btn" @click="openBuy(dm)">{{ dm.buy === 'more' ? $t('lic.more_units') : $t('lic.buy') }}</button>
      <button v-if="isAdmin && st.activated" type="button" class="btn pri" :class="{ busy: renewing }" :disabled="st.busy" @click="renew">{{ $t('lic.sync') }}</button>
    </template>
  </Drawer>

  <!-- 扩容 / 购买抽屉（只能按钮关闭）：联系方式取云平台下发的服务商信息（断网时为最后一次的），没配置时显示“请联系您的服务商” -->
  <Drawer :open="!!bw" icon="license" :title="bw ? $t(bw.buy === 'more' ? 'lic.more_title' : 'lic.buy_title', { name: bw.title }) : ''" :sub="$t('lic.buy_sub')" @close="bw = null">
    <template v-if="bw">
      <DrawerSection :title="$t('lic.renew_sec_device')">
        <KV grid :items="[[$t('lic.machine_code'), '', 'mc'], [$t('lic.col_state'), '', 'st'],
          bw.licensed && bw.quota && bw.used != null && [$t('lic.used'), $t('lic.quota_used', { used: num(bw.used), n: num(bw.quota) })]]">
          <template #mc><span class="mono">{{ st.machine_code }}</span><CopyButton :text="st.machine_code" /></template>
          <template #st><StatusDot :level="bw.st[0]">{{ bw.st[1] }}</StatusDot><span v-if="bw.detail" class="faint">{{ bw.detail }}</span></template>
        </KV>
      </DrawerSection>
      <DrawerSection :title="$t('lic.buy_sec_how')">
        <p class="hint">{{ $t(bw.buy === 'more' ? 'lic.more_how' : 'lic.buy_how') }}</p>
        <KV v-if="contacts.length" grid :items="contacts" />
        <Note v-else kind="info">{{ $t('lic.renew_no_contact') }}</Note>
      </DrawerSection>
      <DrawerSection :title="$t('lic.renew_sec_cloud')">
        <a v-if="st.bound && st.service?.url" :href="st.service.url" target="_blank" rel="noopener" class="btn"><Icon name="cloud" :size="14" /><span class="t">{{ $t('lic.renew_open_cloud') }}</span></a>
        <Note v-else kind="warn">{{ st.service?.url ? $t('lic.renew_bind_first2') : $t('lic.renew_no_cloud2') }}</Note>
      </DrawerSection>
    </template>
    <template #footer>
      <button type="button" class="btn pri" @click="bw = null">{{ $t('common.close') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { usePoll } from '../poll'
import { get, post } from '../api'
import { errText, t, te, tm } from '../i18n'
import { datetime, daysLeft, num, relTime } from '../format'
import { hasRole, session } from '../session'
import { toast } from '../toast'
import { downloadText } from '../csv'
import Badge from '../components/Badge.vue'
import Card from '../components/Card.vue'
import CopyButton from '../components/CopyButton.vue'
import CloudBind from '../components/CloudBind.vue'
import Drawer from '../components/Drawer.vue'
import DrawerSection from '../components/DrawerSection.vue'
import Icon from '../components/Icon.vue'
import KV from '../components/KV.vue'
import Meter from '../components/Meter.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import StatusDot from '../components/StatusDot.vue'
import ZqList from '../components/ZqList.vue'

const st = ref({ machine_code: '', server: false, activated: false, state: '', modules: [] })
const loaded = ref(false)
const code = ref('')
const tried = ref(false)
const busy = ref(false)
const renewing = ref(false)
// 云端不认设备密钥（最近一次通信失败且原因是 unknown_device）：重装后等云平台确认新密钥
const keyWait = computed(() => st.value.last_error === 'license.unknown_device' && st.value.last_try >= (st.value.last_renew || 0))
const error = ref('')
const isAdmin = computed(() => hasRole('admin'))

async function load() {
  try { st.value = await get('/system/license'); loaded.value = true } catch (e) { if (!loaded.value) error.value = errText(e) }
}
usePoll(load, 15000) // 统一轮询：页面隐藏时暂停

// 模块清单（名称、说明、版本、是否收费）：管理员从模块管理取（含没安装的），其他角色只用已安装模块的清单
const catalog = ref([])
onMounted(async () => {
  try { catalog.value = isAdmin.value ? await get('/modules/manage') : [] } catch { catalog.value = [] }
})

// 本机：机器码、场所（激活授权码时云平台给的酒店名称）
const items = computed(() => [[t('lic.machine_code'), st.value.machine_code, 'mc'], st.value.hotel && [t('lic.hotel2'), st.value.hotel]].filter(Boolean))

// 诊断信息：授权状态（ok 或原因）、凭据编号、最近同步
const stateDot = computed(() => {
  const s = st.value.state
  if (s === 'ok') return ['ok', t('lic.diag_ok')]
  if (!s || s === 'not_activated') return ['off', t('lic.diag_none')]
  return ['fault', te('lic.reason.' + s) ? t('lic.reason.' + s) : s]
})
const diagItems = computed(() => [[t('lic.diag_state'), '', 'state'], [t('lic.diag_lid'), '', 'lid'], [t('lic.diag_sync'), '', 'sync']])

// 模块授权表：已安装的收费模块 + 授权里有但没安装的模块（免费模块、系统模块不列）
const modRows = computed(() => {
  const lic = Object.fromEntries((st.value.modules || []).map((m) => [m.name, m]))
  const susp = new Set(st.value.suspended || []) // 云端暂停授权的模块（不带原因）
  const cat = Object.fromEntries(catalog.value.map((m) => [m.name, m]))
  const inst = Object.fromEntries((session.modules || []).map((m) => [m.name, m]))
  const info = (n) => inst[n] || cat[n]
  // 收费：清单里标了 paid；不知道的（授权里有、清单里没有）按收费处理
  const paid = (n) => !info(n)?.system && info(n)?.paid !== false
  const names = [...new Set([...Object.keys(inst), ...Object.keys(lic), ...susp])].filter(paid).filter((n) => inst[n] || lic[n] || susp.has(n))
  const now = Date.now() / 1000
  const leaseOK = st.value.state === 'ok'
  return names.map((n) => {
    const m = inst[n], c = cat[n], l = lic[n]
    // 带到期时间的授权（收费模块试用，2026-11 起云端下发 expires；旧版云端签发的也可能带）：过了按“授权已失效”，没过显示到期日
    const lapsed = !!(l && l.expires && l.expires < now)
    const until = l && l.expires && !lapsed ? l.expires : 0
    // 按台数授权：quota 台数（0 不限），used 模块上报的已用台数（没有上报为 null）；租约里带 quota 或模块上报过用量就算按台数
    const quotaUnit = !!l && (l.quota > 0 || l.used != null)
    const licensed = !!l && !lapsed
    let s
    if (!m) s = ['off', t('lic.not_installed')]
    else if (!l && susp.has(n)) s = ['fault', t('lic.reason.suspended')]
    else if (!l) s = ['fault', t('lic.reason.not_licensed')]
    else if (lapsed) s = ['fault', t('lic.reason.expired')]
    else if (!leaseOK) s = ['warn', t('lic.lease_bad2')]
    else s = ['ok', t('lic.state_ok')]
    // 状态后面的说明（同一行）：终身 / N 台 · 已用 M
    let detail = ''
    if (licensed && quotaUnit) {
      detail = l.quota ? (l.used != null ? t('lic.units_used', { n: num(l.quota), used: num(l.used) }) : t('lic.units', { n: num(l.quota) })) : t('lic.unlimited_units2')
    } else if (licensed) detail = until ? t('lic.until', { d: datetime(until).slice(0, 16), left: daysLeft(until) }) : t('lic.life')
    return {
      name: n, title: m ? tm(m, m.title) : c?.title || n, desc: m ? tm(m, m.description || '') : c?.description || '',
      version: m?.version || c?.installed || '', licensed, quota: l?.quota || 0, used: l?.used ?? null, quotaUnit, until,
      code: l?.code || '', starts: l?.starts || 0, st: s, detail,
      // 扩容 / 购买：按台数的“增加台数”，没授权或试用中（有到期日）的“购买授权”，终身授权的不显示
      buy: licensed ? (quotaUnit ? 'more' : until ? 'buy' : '') : 'buy',
    }
  })
})
const modCols = computed(() => [
  { key: 'title', label: t('lic.col_module') },
  { key: 'auth', label: t('lic.col_auth') },
  { key: 'version', label: t('lic.col_version'), hide: 'sm' },
])
const dm = ref(null)
const openMod = (row) => { dm.value = row }
// 扩容 / 购买抽屉：从模块行或详情抽屉打开（打开时关掉详情抽屉，不叠两层）
const bw = ref(null)
const openBuy = (row) => { dm.value = null; bw.value = row }
const contacts = computed(() => {
  const c = st.value.service || {}
  return [[t('lic.renew_phone'), c.phone], [t('lic.renew_wechat'), c.wechat], [t('lic.renew_email'), c.email], [t('lic.renew_note'), c.note]].filter((x) => x[1])
})

// 导出授权信息（文本文件，售后核对用）：机器码、场所、云平台绑定、各模块授权
function exportInfo() {
  const s = st.value
  const line = (k, v) => `${k}：${v || '—'}`
  const out = [t('lic.export_title'), line(t('lic.export_at'), datetime(Date.now() / 1000)), '',
    line(t('lic.machine_code'), s.machine_code), line(t('lic.hotel2'), s.hotel),
    line(t('cloud.bind_state'), s.bound ? `${t('cloud.bound')} · ${s.device_name || ''}` : t('cloud.unbound')),
    line(t('lic.diag_state'), stateDot.value[1]), line(t('lic.diag_lid'), s.lease_id)]
  out.push('', t('lic.modules_title') + '：')
  for (const r of modRows.value) {
    out.push(`  ${r.title}（${r.name}）：${[r.st[1] + (r.detail || ''), r.version && 'v' + r.version].filter(Boolean).join(' · ')}`)
  }
  if (!modRows.value.length) out.push('  ' + t('common.none'))
  const d = new Date()
  const ymd8 = `${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`
  downloadText(`zhuoqu-license-${(s.machine_code || 'device').replace(/[^A-Za-z0-9-]/g, '')}-${ymd8}.txt`, out.join('\r\n') + '\r\n', 'text/plain')
}

const norm = (c) => c.replace(/\s+/g, '').toUpperCase()
const codeOK = computed(() => /^[A-Z0-9-]{4,40}$/.test(norm(code.value)))
const errLabel = (c) => (te('errors.' + c) ? t('errors.' + c) : c)

// 复制机器码（剪贴板不可用时退回到选中文本复制）
async function copyCode() {
  const text = st.value.machine_code
  try { await navigator.clipboard.writeText(text) } catch {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    ta.remove()
  }
  toast(t('common.copied'))
}

async function activate() {
  tried.value = true
  if (!codeOK.value || busy.value) return
  error.value = ''
  busy.value = true
  try {
    st.value = await post('/system/license/activate', { code: norm(code.value) })
    code.value = ''
    tried.value = false
    toast(t('lic.activated'))
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

async function renew() {
  renewing.value = true
  try {
    st.value = await post('/system/license/renew')
    toast(t('lic.synced'))
  } catch (e) { toast(errText(e), 'danger') } finally { renewing.value = false }
}

// 绑定方式一：填写云平台账号的绑定码（20 位字母和数字，和机器码同一种格式；不分大小写，忽略空格和横线）+ 设备名称；前后端都校验
const bForm = reactive({ code: '', name: '' })
const bTried = ref(false)
const binding = ref(false)
const bindErr = ref('')
const cleanBind = (s) => s.replace(/[\s-]/g, '').toUpperCase()
const bindCodeOK = computed(() => /^[A-Z2-7]{20}$/.test(cleanBind(bForm.code)))
const bindNameOK = computed(() => { const n = bForm.name.trim(); return n.length > 0 && [...n].length <= 64 && !/[\x00-\x1f\x7f]/.test(n) })
async function bindCloud() {
  bTried.value = true
  if (!bindCodeOK.value || !bindNameOK.value || binding.value) return
  bindErr.value = ''
  binding.value = true
  try {
    st.value = await post('/system/license/bind', { code: cleanBind(bForm.code), name: bForm.name.trim() })
    Object.assign(bForm, { code: '', name: '' })
    bTried.value = false
    toast(t('cloud.bind_done'))
  } catch (e) { bindErr.value = errText(e) } finally { binding.value = false }
}
</script>

<style scoped>
.lic-hold { margin-bottom: 16px; }
.lic-code { width: 240px; text-transform: uppercase; }
.lic-name { width: 240px; }
.lic-gap { margin: 12px 0 0; }
</style>
