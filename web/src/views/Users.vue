<template>
  <!-- 账号设置：管理员、工程、前台账号；可限制每个账号的登录地址 -->
  <PageHeader :title="$t('menu.users')" :hint="$t('users.page_hint')">
    <template #actions>
      <!-- 账号策略：要求所有管理员开启两步验证（开启前自己必须已开启） -->
      <ConfirmSwitch id="us-policy" v-model="policy" :action="setPolicy" :off-message="$t('users.policy_off_confirm')" :label="$t('users.require_2fa')">
        {{ $t('users.require_2fa') }}
      </ConfirmSwitch>
    </template>
  </PageHeader>
  <ZqList ref="list" :rows="users" :loaded="loaded" store-key="users" :columns="columns" :filters="filters"
    :placeholder="$t('users.search')" :add-label="$t('users.add')" :empty-text="$t('users.empty')" empty-icon="user-circle"
    name-key="username" :can-pick="notSelf" :can-delete="notSelf" :delete-action="removeMany" :row-class="(u) => (u.disabled ? 'zq-row-off' : '')" exportable
    :importer="importer" :export-columns="exportCols" @add="openCreate" @edit="openEdit">
    <template #cell-username="{ row }">
      <b>{{ row.username }}</b> <Chip v-if="row.id === session.user.id" tone="info">{{ $t('users.current') }}</Chip>
      <span v-if="row.display_name" class="sub2">{{ row.display_name }}</span>
    </template>
    <template #cell-role="{ row }"><Chip :tone="row.role === 'admin' ? 'info' : ''">{{ roleLabel(row.role) }}</Chip></template>
    <template #cell-allow_ips="{ row }">
      <span v-if="!row.allow_ips?.length" class="faint">{{ $t('users.allow_any') }}</span>
      <span v-else class="mono" :title="row.allow_ips.join('\n')">{{ row.allow_ips.slice(0, 2).join('、') }}<span v-if="row.allow_ips.length > 2" class="faint">{{ $t('users.allow_more', { n: row.allow_ips.length }) }}</span></span>
    </template>
    <template #cell-two_factor="{ row }">
      <StatusDot v-if="row.two_factor" level="ok">{{ $t('tfa.on_short') }}</StatusDot>
      <StatusDot v-else level="off">{{ $t('tfa.off_short') }}</StatusDot>
    </template>
    <template #cell-last_login_at="{ row }">
      <span v-if="row.last_login_at" :title="datetime(row.last_login_at)">{{ relTime(row.last_login_at) }}<template v-if="row.last_login_ip"> · <span class="mono">{{ row.last_login_ip }}</span></template></span>
      <span v-else>—</span>
    </template>
    <template #cell-status="{ row }">
      <StatusDot v-if="row.disabled" level="off">{{ $t('users.disabled') }}</StatusDot>
      <StatusDot v-else-if="row.locked" level="fault" :title="$t('users.locked_until', { t: datetime(row.locked_until) })">{{ $t('users.locked') }}</StatusDot>
      <StatusDot v-else level="ok">{{ $t('users.normal') }}</StatusDot>
      <span v-if="!row.locked && row.fails" class="sub2 warn-t">{{ $t('users.fails_n', { n: row.fails }) }}</span>
    </template>
    <template #ops="{ row }">
      <ConfirmButton v-if="row.locked" btn-class="btn link" :danger="false" :title="$t('users.unlock')" :message="$t('users.unlock_confirm', { name: row.username })" :action="() => unlock(row)">
        <Icon name="lock" :size="14" /><span class="t">{{ $t('users.unlock') }}</span>
      </ConfirmButton>
      <button type="button" class="btn link" :title="$t('users.reset_password')" :aria-label="$t('users.reset_password')" @click.stop="openReset(row)">
        <Icon name="key" :size="14" /><span class="t">{{ $t('users.reset_password') }}</span>
      </button>
    </template>
  </ZqList>

  <!-- 新建 / 编辑账号 -->
  <Drawer :open="ed.open" icon="user-circle" :title="ed.id ? ed.username : $t('users.add')" :sub="ed.id ? $t('users.edit_sub') : $t('users.add_sub')" @close="ed.open = false">
    <!-- 编辑时先看概况（最近登录、失败次数等），下面再改 -->
    <DrawerSection v-if="ed.id && ed.row" :title="$t('users.sec_overview')">
      <KV grid :items="[
        [$t('users.username'), '', 'who'], [$t('users.role'), '', 'role'], [$t('users.allow_ips'), ed.row.allow_ips?.length ? ed.row.allow_ips.join('、') : $t('users.allow_any')],
        [$t('users.last_login'), ed.row.last_login_at ? relTime(ed.row.last_login_at) + (ed.row.last_login_ip ? ' · ' + ed.row.last_login_ip : '') : ''],
        [$t('users.status'), '', 'st'], [$t('users.fails'), String(ed.row.fails || 0)], [$t('tfa.title'), ed.row.two_factor ? $t('tfa.on_short') : $t('tfa.off_short')],
        [$t('users.created'), ed.row.created_at ? relTime(ed.row.created_at) : ''],
      ]">
        <template #who><b>{{ ed.row.username }}</b><span v-if="ed.row.display_name" class="sub2">{{ ed.row.display_name }}</span></template>
        <template #role><Chip :tone="ed.row.role === 'admin' ? 'info' : ''">{{ roleLabel(ed.row.role) }}</Chip></template>
        <template #st>
          <StatusDot v-if="ed.row.disabled" level="off">{{ $t('users.disabled') }}</StatusDot>
          <StatusDot v-else-if="ed.row.locked" level="fault">{{ $t('users.locked') }}</StatusDot>
          <StatusDot v-else level="ok">{{ $t('users.normal') }}</StatusDot>
        </template>
      </KV>
    </DrawerSection>
    <DrawerSection :title="ed.id ? $t('users.sec_edit') : $t('users.sec_settings')">
    <div class="form">
      <div class="fld" :class="{ 'has-err': nameBad }">
        <label class="req" for="us-name">{{ $t('users.username') }}</label>
        <input id="us-name" v-model.trim="ed.username" class="inp" :disabled="!!ed.id" maxlength="32" :placeholder="$t('users.username_ph')" autocomplete="off" />
        <div class="err-t">{{ $t('errors.user.bad_username') }}</div>
      </div>
      <div class="fld">
        <label for="us-dname">{{ $t('users.display_name') }}</label>
        <input id="us-dname" v-model.trim="ed.display_name" class="inp" maxlength="32" />
      </div>
      <div class="fld">
        <label class="req">{{ $t('users.role') }}</label>
        <Seg v-model="ed.role" :options="ROLES.map((r) => ({ value: r, label: roleLabel(r) }))" />
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('roles.hint') }}</span></div>
      </div>
      <div v-if="!ed.id" class="fld" :class="{ 'has-err': ed.tried && !ed.password }">
        <label class="req" for="us-pw">{{ $t('users.initial_password') }}</label>
        <PasswordInput id="us-pw" v-model="ed.password" autocomplete="new-password" />
        <PasswordRules :password="ed.password" />
        <div class="err-t">{{ $t('validate.required') }}</div>
      </div>
      <div class="fld" :class="{ 'has-err': badAllow }">
        <label for="us-allow">{{ $t('users.allow_ips') }}</label>
        <textarea id="us-allow" v-model="ed.allow" rows="3" class="inp mono" :placeholder="$t('users.allow_ph')" />
        <div class="err-t">{{ $t('errors.user.bad_allow_ip', { value: badAllow }) }}</div>
        <div v-if="!badAllow" class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('users.allow_hint') }}</span></div>
      </div>
      <!-- 两步验证：只能由账号自己开启；管理员可以重置别人的（对方丢了手机时） -->
      <div v-if="ed.id" class="fld swrow">
        <div>
          <label>{{ $t('tfa.title') }}</label>
          <div class="hint">{{ ed.row?.two_factor ? $t('users.tfa_on_hint') : $t('users.tfa_off_hint') }}</div>
        </div>
        <ConfirmButton v-if="ed.row?.two_factor && ed.id !== session.user.id" btn-class="btn sm" :title="$t('users.reset_2fa')" :ok-text="$t('users.reset_2fa')"
          :message="$t('users.reset_2fa_confirm', { name: ed.username })" :action="() => resetTfa(ed.row)">
          <Icon name="shield-lock" :size="14" />{{ $t('users.reset_2fa') }}
        </ConfirmButton>
        <StatusDot v-else :level="ed.row?.two_factor ? 'ok' : 'off'">{{ ed.row?.two_factor ? $t('tfa.on_short') : $t('tfa.off_short') }}</StatusDot>
      </div>
      <div v-if="ed.id" class="fld swrow">
        <div><label>{{ $t('users.disable') }}</label><div class="hint">{{ $t('users.disable_hint') }}</div></div>
        <Switch v-model="ed.disabled" :label="$t('users.disable')" />
      </div>
      <Note v-if="ed.error" kind="bad">{{ ed.error }}</Note>
    </div>
    </DrawerSection>
    <template #footer>
      <button v-if="ed.id && ed.id !== session.user.id" type="button" class="btn danger start" @click="list.askDelete([ed.row])"><Icon name="trash" :size="14" />{{ $t('common.delete') }}</button>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" @click="save">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 重置密码 -->
  <Drawer :open="rs.open" icon="key" :title="$t('users.reset_title', { name: rs.username })" :sub="$t('users.reset_hint')" @close="rs.open = false">
    <div class="form">
      <div class="fld">
        <label class="req" for="us-rpw">{{ $t('password.new') }}</label>
        <PasswordInput id="us-rpw" v-model="rs.password" autocomplete="new-password" />
        <PasswordRules :password="rs.password" />
      </div>
      <Note v-if="rs.error" kind="bad">{{ rs.error }}</Note>
    </div>
    <template #footer>
      <button type="button" class="btn ghost" @click="rs.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: rs.busy }" @click="doReset">{{ $t('common.ok') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import Icon from '../components/Icon.vue'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Drawer from '../components/Drawer.vue'
import DrawerSection from '../components/DrawerSection.vue'
import KV from '../components/KV.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import Seg from '../components/Seg.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import ZqList from '../components/ZqList.vue'
import PasswordInput from './PasswordInput.vue'
import PasswordRules from './PasswordRules.vue'
import { del, get, post, put } from '../api'
import { session, ROLES, roleLabel } from '../session'
import { errText, t } from '../i18n'
import { datetime, relTime } from '../format'
import { toast, toastError } from '../toast'
import { isCIDR, isIPv4 } from '../validate'

const list = ref(null)
const users = ref([])
const loaded = ref(false)
const notSelf = (u) => u.id !== session.user?.id

const columns = computed(() => [
  { key: 'username', label: t('users.username'), csv: (u) => (u.display_name ? `${u.username}（${u.display_name}）` : u.username) },
  { key: 'role', hide: 'sm', label: t('users.role'), csv: (u) => roleLabel(u.role) },
  { key: 'allow_ips', class: 'hide-sm', label: t('users.allow_ips'), hide: 'md', csv: (u) => (u.allow_ips?.length ? u.allow_ips.join(' ') : t('users.allow_any')) },
  { key: 'two_factor', class: 'hide-sm', label: t('tfa.title'), hide: 'md', csv: (u) => (u.two_factor ? t('tfa.on_short') : t('tfa.off_short')) },
  { key: 'last_login_at', label: t('users.last_login'), class: 'faint', hide: 'sm', csv: (u) => (u.last_login_at ? datetime(u.last_login_at) + (u.last_login_ip ? ' ' + u.last_login_ip : '') : '') },
  { key: 'created_at', label: t('users.created'), hide: 'all', csv: (u) => datetime(u.created_at) },
  { key: 'status', label: t('users.status'), csv: (u) => (u.disabled ? t('users.disabled') : u.locked ? t('users.locked') : t('users.normal')) },
])
const filters = computed(() => [
  { value: 'all', label: t('list.all') },
  ...ROLES.map((r) => ({ value: r, label: roleLabel(r), test: (u) => u.role === r })),
])

// ---------- 导入 / 导出：导出的列可以直接改了再导入（导入要填初始密码） ----------
const exportCols = computed(() => [
  { key: 'username', label: t('users.username'), csv: (u) => u.username },
  { key: 'display_name', label: t('users.display_name'), csv: (u) => u.display_name || '' },
  { key: 'role', label: t('users.role'), csv: (u) => roleLabel(u.role) },
  { key: 'allow_ips', label: t('users.allow_ips'), csv: (u) => (u.allow_ips || []).join(' ') },
  'last_login_at', 'status',
])
// 角色：认代码（admin）和显示名（管理员）
const roleOf = (v) => ROLES.find((r) => r === v.toLowerCase() || roleLabel(r) === v) || ''
const importer = computed(() => ({
  columns: [
    { key: 'username', label: t('users.username'), required: true, check: (v) => (/^[A-Za-z][A-Za-z0-9_.-]{2,31}$/.test(v) ? '' : t('errors.user.bad_username')) },
    { key: 'display_name', label: t('users.display_name'), default: '' },
    { key: 'role', label: t('users.role'), required: true, check: (v) => (roleOf(v) ? '' : t('users.bad_role')) },
    { key: 'allow_ips', label: t('users.allow_ips'), default: '', check: (v) => { const bad = v.split(/[\s;；、]+/).filter(Boolean).find((x) => !(isIPv4(x) || isCIDR(x))); return bad ? t('errors.user.bad_allow_ip', { value: bad }) : '' } },
    { key: 'password', label: t('users.initial_password'), required: true },
  ],
  unique: 'username',
  example: 'frontdesk2,前台 小李,前台,,Hotel@2026',
  hint: t('users.import_hint'),
  save: async (rows) => {
    const r = await post('/users/import', { users: rows.map((x) => ({ username: x.username, display_name: x.display_name, role: roleOf(x.role), allow_ips: x.allow_ips.split(/[\s;；、]+/).filter(Boolean), password: x.password })) })
    await load()
    const sk = r.skipped || []
    toast(sk.length ? t('users.import_partial', { n: r.created, m: sk.length, list: sk.slice(0, 3).map((x) => `${x.username}（${errText({ code: x.code })}）`).join('、') }) : t('users.import_done', { n: r.created }), sk.length ? 'warning' : 'success')
  },
}))

async function load() {
  try { users.value = await get('/users') } catch (e) { toastError(e) }
  loaded.value = true
}
onMounted(() => {
  load()
  get('/users/policy').then((v) => { policy.value = !!v.require_admin_2fa }).catch(() => {})
})

// ---------- 两步验证：账号策略、重置别人的两步验证 ----------
const policy = ref(false)
async function setPolicy(on) {
  try {
    await put('/users/policy', { require_admin_2fa: on })
    toast(on ? t('users.policy_on') : t('users.policy_off'))
  } catch (e) { toastError(e); throw e }
}
async function resetTfa(u) {
  try {
    const nu = await del(`/users/${u.id}/2fa`)
    toast(t('users.reset_2fa_done'))
    if (ed.row?.id === u.id) ed.row = nu
    load()
  } catch (e) { toastError(e) }
}

// ---------- 新建 / 编辑 ----------
const ed = reactive({ open: false, id: 0, row: null, username: '', display_name: '', role: 'frontdesk', password: '', disabled: false, allow: '', error: '', busy: false, tried: false })
// 账号：字母开头，3–32 位，字母、数字、下划线、点、短横线（与后端一致）；点保存后才提示
const nameBad = computed(() => ed.tried && !ed.id && !/^[A-Za-z][A-Za-z0-9_.-]{2,31}$/.test(ed.username))
// 允许访问网段：每行（或逗号分隔）一个 IPv4 地址或网段；逐条做前端格式检查，后端会再校验
const allowList = () => ed.allow.split(/[\n,，\s]+/).map((x) => x.trim()).filter(Boolean)
const badAllow = computed(() => allowList().find((x) => !(isIPv4(x) || isCIDR(x))) || '')

function openCreate() {
  Object.assign(ed, { open: true, id: 0, row: null, username: '', display_name: '', role: 'frontdesk', password: '', disabled: false, allow: '', error: '', tried: false })
}
function openEdit(u) {
  Object.assign(ed, { open: true, id: u.id, row: u, username: u.username, display_name: u.display_name, role: u.role, password: '', disabled: u.disabled, allow: (u.allow_ips || []).join('\n'), error: '', tried: false })
}
async function save() {
  ed.tried = true
  if (nameBad.value || badAllow.value || (!ed.id && !ed.password)) return
  ed.error = ''
  ed.busy = true
  try {
    const body = { username: ed.username, display_name: ed.display_name, role: ed.role, password: ed.password, disabled: ed.disabled, allow_ips: allowList() }
    if (ed.id) await put(`/users/${ed.id}`, body)
    else await post('/users', body)
    toast(ed.id ? t('users.updated') : t('users.added'))
    ed.open = false
    load()
  } catch (e) { ed.error = errText(e) } finally { ed.busy = false }
}

// ---------- 删除（单个、批量；不能删自己） ----------
async function removeMany(ids) {
  try {
    for (const id of ids) await del(`/users/${id}`)
    toast(t('users.deleted'))
    if (ids.includes(ed.id)) ed.open = false
  } finally { load() }
}

// ---------- 重置密码、解锁 ----------
const rs = reactive({ open: false, id: 0, username: '', password: '', error: '', busy: false })
function openReset(u) { Object.assign(rs, { open: true, id: u.id, username: u.username, password: '', error: '' }) }
async function doReset() {
  rs.error = ''
  rs.busy = true
  try {
    await put(`/users/${rs.id}/password`, { password: rs.password })
    toast(t('users.password_reset'))
    rs.open = false
  } catch (e) { rs.error = errText(e) } finally { rs.busy = false }
}
async function unlock(u) {
  try { await post(`/users/${u.id}/unlock`); toast(t('users.unlocked')); load() } catch (e) { toastError(e) }
}
</script>
