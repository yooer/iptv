<template>
  <!-- 模块管理：已安装 + 可安装的模块（管理员），安装、升级、卸载、离线上传模块包；工程角色只看已安装的。
       模块名称下面小字写模块 ID 和说明；有新版本时版本下面写“可升级到”和“更新说明”（点开看完整说明） -->
  <PageHeader :title="$t('menu.modules')" :hint="isAdmin ? $t('modules.hint2') : $t('modules.page_hint')">
    <template v-if="isAdmin" #actions>
      <!-- 检查更新：向升级源（云平台）检查一次；旁边写上次检查的时间（每天自动检查一次）或失败 -->
      <span v-if="chk.check_error" class="mo-chk"><StatusDot level="warn">{{ $t('modules.check_failed') }}</StatusDot></span>
      <span v-else-if="chk.checked" class="mo-chk faint">{{ $t('modules.checked', { t: shortTime(chk.checked) }) }}</span>
      <button type="button" class="btn ghost" :class="{ busy: refreshing }" @click="refresh"><Icon name="refresh" :size="14" />{{ $t('modules.check_update') }}</button>
      <button type="button" class="btn" :class="{ busy }" @click="pick"><Icon name="upload" :size="14" />{{ $t('modules.offline_install') }}</button>
      <input ref="file" type="file" accept=".tar" class="sr-only" tabindex="-1" aria-hidden="true" @change="uploadPackage" />
    </template>
  </PageHeader>

  <ZqList :rows="rows" :loaded="loaded" row-key="name" store-key="modules" :columns="columns" :filters="isAdmin ? filters : undefined" :selectable="false"
    :placeholder="$t('modules.search')" :empty-text="$t('modules.empty')" empty-icon="package">
    <template #cell-title="{ row }"><b>{{ title(row) }}</b><span class="sub2 mono mo-id">{{ row.name }}</span><span v-if="desc(row)" class="sub2 mo-desc">{{ desc(row) }}</span></template>
    <!-- 版本：已安装的版本（可升级时下面写“可升级到”），没装的写可安装版本 -->
    <template #cell-installed="{ row }">
      <template v-if="row.installed">
        <span class="num">{{ row.installed }}</span>
        <span v-if="isAdmin && row.upgradable" class="sub2 mo-ver">{{ $t('modules.can_upgrade', { v: row.available }) }}<template v-if="row.notes"> ·
          <button type="button" class="btn link mo-notes" @click="notes = row">{{ $t('modules.notes') }}</button></template></span>
      </template>
      <template v-else><span class="num faint">{{ row.available || '—' }}</span><span class="sub2 mo-ver">{{ $t('modules.not_installed') }}<template v-if="isAdmin && row.notes"> ·
        <button type="button" class="btn link mo-notes" @click="notes = row">{{ $t('modules.notes') }}</button></template></span></template>
      <!-- 正在安装 / 升级 / 回退这个模块：后台任务的阶段和下载进度（刷新页面后继续显示） -->
      <span v-if="job.running && job.name === row.name" class="sub2 mo-ver"><StatusDot level="warn">{{ jobText }}</StatusDot></span>
      <!-- 模块版本独立于固件：新版本要求更新的固件时提示，并给管理员升级固件的入口 -->
      <span v-if="row.needs_core" class="sub2 mo-ver"><Chip tone="warn">{{ $t('modules.needs_core', { v: row.needs_core }) }}</Chip><template v-if="isAdmin"> ·
        <router-link to="/system/upgrade" class="btn link mo-notes">{{ $t('modules.go_upgrade') }}</router-link></template></span>
    </template>
    <template #cell-type="{ row }">
      <Chip v-if="row.system" tone="muted">{{ $t('modules.system2') }}</Chip>
      <Chip v-else :tone="row.paid ? 'info' : ''">{{ row.paid ? $t('modules.paid') : $t('modules.free') }}</Chip>
    </template>
    <template #cell-license="{ row }">
      <template v-if="!row.license"><span class="faint">{{ row.system ? $t('modules.sys_module') : row.paid ? '—' : $t('modules.lic_free') }}</span></template>
      <span v-else-if="!row.license.paid" class="faint">{{ row.system ? $t('modules.sys_module') : $t('modules.lic_free') }}</span>
      <template v-else-if="row.license.licensed">
        <StatusDot level="ok">{{ $t('modules.lic_ok') }}</StatusDot>
        <!-- 带到期时间的（收费模块试用）显示到期日，不再显示“终身” -->
        <span class="faint">{{ row.license.quota ? $t('modules.lic_units', { n: num(row.license.quota) }) : row.license.expires > nowSec() ? $t('modules.lic_until', { d: datetime(row.license.expires).slice(0, 16), left: daysLeft(row.license.expires) }) : $t('modules.lic_life') }}</span>
      </template>
      <StatusDot v-else level="fault">{{ $t('modules.lic_' + (row.license.reason || 'none')) }}</StatusDot>
    </template>
    <!-- 启用：系统模块始终启用；停用后菜单不再显示、模块服务停止（配置保留） -->
    <template #cell-enabled="{ row }">
      <span v-if="row.system" class="faint">{{ $t('modules.always_on') }}</span>
      <span v-else-if="!row.installed" class="faint">—</span>
      <ConfirmSwitch v-else :model-value="row.enabled !== false" :label="$t('modules.enabled')" :off-message="$t('modules.disable_confirm', { name: title(row) })" :action="(v) => setEnabled(row, v)" />
    </template>
    <!-- 行内操作（管理员）：安装、升级、卸载 -->
    <template v-if="isAdmin" #ops="{ row }">
      <ConfirmButton v-if="!job.running && canTrial(row)" btn-class="btn link" :danger="false" :title="$t('modules.install_trial')" :ok-text="$t('modules.install')"
        :message="$t('modules.install_trial_confirm', { name: title(row), v: row.available })" :action="() => installTrial(row)">
        <Icon name="cloud" :size="14" /><span class="t">{{ $t('modules.install_trial') }}</span>
      </ConfirmButton>
      <ConfirmButton v-if="!job.running && !row.installed && row.available && !row.needs_core" btn-class="btn link" :danger="false" :title="$t('modules.install')" :ok-text="$t('modules.install')"
        :message="$t('modules.install_confirm', { name: title(row), v: row.available })" :action="() => install(row.name, 'online')">
        <Icon name="download" :size="14" /><span class="t">{{ $t('modules.install') }}</span>
      </ConfirmButton>
      <ConfirmButton v-if="!job.running && row.upgradable && !row.needs_core" btn-class="btn link" :danger="false" :title="$t('modules.upgrade')" :ok-text="$t('modules.upgrade')"
        :message="$t('modules.upgrade_confirm', { name: title(row), v: row.available })" :action="() => install(row.name, 'online')">
        <Icon name="arrow-up" :size="14" /><span class="t">{{ $t('modules.upgrade') }}</span>
      </ConfirmButton>
      <!-- 回退到上一版本（升级前保存的安装包；回退前自动备份配置） -->
      <ConfirmButton v-if="!job.running && row.previous" btn-class="btn link" :danger="false" :title="$t('modules.rollback')" :ok-text="$t('modules.rollback')"
        :message="$t('modules.rollback_confirm', { name: title(row), v: row.previous })" :action="() => rollback(row)">
        <Icon name="arrow-back-up" :size="14" /><span class="t">{{ $t('modules.rollback_to', { v: row.previous }) }}</span>
      </ConfirmButton>
      <!-- 重启：只重启模块的服务程序（配置不动），等它重新可用才提示成功；停用的模块没有 -->
      <ConfirmButton v-if="!job.running && row.installed && row.enabled !== false" btn-class="btn link" :danger="false" :title="$t('modules.restart')" :ok-text="$t('modules.restart')"
        :message="$t('modules.restart_confirm', { name: title(row), hint: te('modules.restart_hint_' + row.name) ? t('modules.restart_hint_' + row.name) : '' })" :action="() => restart(row)">
        <Icon name="rotate-clockwise" :size="14" /><span class="t">{{ $t('modules.restart') }}</span>
      </ConfirmButton>
      <ConfirmButton v-if="!job.running && row.installed && !row.system" :title="$t('modules.uninstall')" :ok-text="$t('modules.uninstall')" :message="$t('modules.uninstall_confirm', { name: title(row) })" :action="() => uninstall(row)">
        <Icon name="trash" :size="14" /><span class="t">{{ $t('modules.uninstall') }}</span>
      </ConfirmButton>
    </template>
  </ZqList>

  <!-- 新版本的更新说明（每行一条；只能按钮关闭） -->
  <Modal :open="!!trialOf" :title="trialOf ? $t('modules.trial_title', { name: trialOf.title }) : ''" @close="trialOf = null">
    <p v-if="trialOf && trialOf.url">{{ $t('modules.trial_hint') }}</p>
    <p v-else-if="trialOf">{{ $t('modules.trial_bind_first') }}<router-link to="/system/license" @click="trialOf = null">{{ $t('modules.trial_to_bind') }}</router-link></p>
    <template #footer>
      <button type="button" class="btn ghost" @click="trialOf = null">{{ $t('common.close') }}</button>
      <a v-if="trialOf && trialOf.url" :href="trialOf.url" target="_blank" rel="noopener" class="btn pri" @click="trialOf = null"><Icon name="cloud" :size="14" />{{ $t('modules.trial_go') }}</a>
    </template>
  </Modal>
  <Modal :open="!!notes" :title="notes ? $t('modules.notes_title', { name: title(notes), v: notes.available }) : ''" @close="notes = null">
    <ul v-if="noteLines.length" class="mo-note-l">
      <li v-for="(x, i) in noteLines" :key="i">{{ x }}</li>
    </ul>
    <template #footer>
      <button type="button" class="btn ghost" @click="notes = null">{{ $t('common.close') }}</button>
      <ConfirmButton v-if="notes && (notes.upgradable || !notes.installed) && !notes.needs_core && notes.available" btn-class="btn pri" :danger="false"
        :ok-text="notes.installed ? $t('modules.upgrade') : $t('modules.install')"
        :message="$t(notes.installed ? 'modules.upgrade_confirm' : 'modules.install_confirm', { name: title(notes), v: notes.available })" :action="() => install(notes.name, 'online')">
        {{ notes.installed ? $t('modules.upgrade') : $t('modules.install') }}
      </ConfirmButton>
    </template>
  </Modal>

  <!-- 上传的模块包里的模块：逐个安装 -->
  <Modal :open="up.open" :title="$t('modules.upload_title')" @close="up.open = false">
    <Empty v-if="!up.modules.length" small icon="package" :title="$t('modules.upload_empty')" />
    <div v-else class="tbl-wrap">
      <table class="tbl">
        <tbody>
          <tr v-for="m in up.modules" :key="m.name">
            <td><b>{{ m.title }}</b> <span class="mono faint">{{ m.name }}</span></td>
            <td class="num">{{ m.version }}</td>
            <td class="r"><button type="button" class="btn pri sm" :class="{ busy }" @click="installUploaded(m)">{{ $t('modules.install') }}</button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <template #footer><button type="button" class="btn ghost" @click="up.open = false">{{ $t('common.close') }}</button></template>
  </Modal>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { datetime, daysLeft, num } from '../format'
const nowSec = () => Date.now() / 1000
import { get, post, put, del, upload } from '../api'
import { session } from '../session'
import { shortTime } from '../alertfmt'
import { t, te, tm } from '../i18n'
import { toast, toastError } from '../toast'
import Icon from '../components/Icon.vue'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Empty from '../components/Empty.vue'
import Modal from '../components/Modal.vue'
import PageHeader from '../components/PageHeader.vue'
import StatusDot from '../components/StatusDot.vue'
import ZqList from '../components/ZqList.vue'
import { canTrial, trialURL } from '../trial.js'

const isAdmin = computed(() => session.user?.role === 'admin')
const items = ref([])
const loaded = ref(!isAdmin.value)
const busy = ref(false)
const file = ref(null)
const up = reactive({ open: false, modules: [] })
// 更新说明弹窗：每行一条（去掉行首的“- ”“• ”“1. ”）
const notes = ref(null)
const noteLines = computed(() => String(notes.value?.notes || '').split('\n').map((x) => x.replace(/^\s*(?:[-*•·]|\d+[.、])\s*/, '').trim()).filter(Boolean))

// 管理员看到已安装 + 可安装的模块；工程角色只看已安装的
const rows = computed(() => (isAdmin.value ? items.value : session.modules.map((m) => ({ ...m, installed: m.version }))))
const manifest = (m) => session.modules.find((x) => x.name === m.name)
const title = (m) => (manifest(m) ? tm(manifest(m), manifest(m).title) : m.title)
const desc = (m) => (manifest(m) ? tm(manifest(m), manifest(m).description) : m.description)

const columns = computed(() => [
  { key: 'title', label: t('modules.module'), class: 'wrap', format: (v, m) => title(m) },
  { key: 'name', label: t('modules.id'), class: 'mono', hide: 'all' },
  { key: 'type', label: t('modules.type'), hide: 'sm', csv: (m) => (m.system ? t('modules.system2') : m.paid ? t('modules.paid') : t('modules.free')) },
  { key: 'installed', label: t('modules.version'), format: (v) => v || t('modules.not_installed') },
  isAdmin.value && { key: 'license', label: t('modules.license'), hide: 'sm', csv: false },
  isAdmin.value && { key: 'enabled', label: t('modules.enabled'), csv: (m) => (m.system || m.enabled ? t('modules.on') : t('modules.off')) },
].filter(Boolean))
const filters = computed(() => [
  { value: 'all', label: t('list.all') },
  { value: 'in', label: t('modules.f_installed'), test: (m) => !!m.installed },
  { value: 'out', label: t('modules.not_installed'), test: (m) => !m.installed },
])

// 上次检查更新的时间和结果（与固件共用一次检查：升级源的清单里同时有固件和模块）
const chk = ref({})
async function load() {
  if (!isAdmin.value) return
  try { items.value = await get('/modules/manage') } catch (e) { if (e.code !== 'system.unavailable') toastError(e) }
  try { chk.value = await get('/system/upgrade') } catch { /* 没有升级功能（开发环境）时不显示 */ }
  loaded.value = true
}
// 刷新：先向升级源（云平台）检查一次，刚发布的模块（如 IPTV）马上出现在列表里；检查失败（断网）也照常列出
const refreshing = ref(false)
async function refresh() {
  refreshing.value = true
  let failed = false
  try { await post('/system/upgrade/check') } catch { failed = true /* 检查失败不影响列出已安装的模块 */ }
  await load()
  refreshing.value = false
  const n = items.value.filter((m) => m.upgradable).length
  if (failed) toast(t('modules.check_failed'), 'danger')
  else toast(n ? t('modules.n_upgradable', { n }) : t('modules.all_latest'))
}
// 安装或卸载后刷新菜单（模块的菜单来自已安装模块的清单）
async function afterChange(msg) {
  if (msg) toast(msg)
  try { session.modules = await get('/modules'); session.modulesLoaded = true } catch { /* 忽略 */ }
  await load()
}
// 安装、升级、回退是后台任务：接口马上返回，这里每秒查一次进度，结束后提示结果并刷新菜单和列表。
// 刷新或重新打开页面时，有任务在进行就接着显示进度（结果只提示自己看着的那次）。
const job = ref({})
let jobTimer = null
const jobText = computed(() => {
  const j = job.value
  const pct = j.total > 0 ? Math.min(100, Math.floor((j.done * 100) / j.total)) : 0
  return t('modules.job_' + (j.phase || 'download'), { p: pct })
})
function watchJob(id) {
  clearInterval(jobTimer)
  jobTimer = setInterval(async () => {
    let j
    try { j = await get('/modules/job') } catch { return }
    job.value = j
    if (j.running) return
    clearInterval(jobTimer)
    if (id && j.id !== id) return
    if (j.error) {
      toastError({ code: j.error })
      await afterChange('')
    } else {
      await afterChange(t('modules.job_ok_' + j.action, { name: j.title || j.name, v: j.version }))
      if (j.action === 'install' && trialAfter === j.name) await showTrial(j.name, j.title || j.name)
    }
    trialAfter = ''
  }, 1000)
}
onUnmounted(() => clearInterval(jobTimer))
async function startJob(req) {
  busy.value = true
  try {
    const r = await req()
    up.open = false
    notes.value = null
    job.value = r.job
    watchJob(r.job.id)
  } catch (e) { toastError(e) } finally { busy.value = false }
}
const install = (name, from) => startJob(() => post('/modules/install', { name, from }))
// 安装并申请试用：装好后弹窗，点按钮打开云平台申请（等用户点，浏览器不拦新窗口）；没绑定云平台时提示先绑定。
let trialAfter = ''
const trialOf = ref(null)
function installTrial(row) {
  trialAfter = row.name
  return install(row.name, 'online')
}
async function showTrial(name, title) {
  let lic = null
  try { lic = await get('/system/license') } catch { /* 读不到按没绑定提示 */ }
  trialOf.value = { name, title, url: trialURL(lic, name) }
}
const installUploaded = (m) => install(m.name, 'upload')
async function setEnabled(m, enabled) {
  try { await put(`/modules/${m.name}/state`, { enabled }); await afterChange(enabled ? t('modules.enabled_ok') : t('modules.disabled_ok')) } catch (e) { toastError(e); throw e }
}
const rollback = (m) => startJob(() => post(`/modules/${m.name}/rollback`))
// 重启：接口等模块重新可用才返回（最长约 20 秒）
async function restart(m) {
  try { await post(`/modules/${m.name}/restart`); await afterChange(t('modules.restart_ok', { name: title(m) })) } catch (e) { toastError(e) }
}
async function uninstall(m) {
  try { await del('/modules/' + m.name); await afterChange(t('modules.uninstalled_ok')) } catch (e) { toastError(e) }
}
const pick = () => file.value.click()
async function uploadPackage(e) {
  const f = e.target.files[0]
  e.target.value = ''
  if (!f) return
  const form = new FormData()
  form.append('file', f)
  busy.value = true
  try { const r = await upload('/system/upgrade/upload', form); up.modules = r.modules || []; up.open = true } catch (err) { toastError(err) } finally { busy.value = false }
}
onMounted(async () => {
  await load()
  if (!isAdmin.value) return
  try { const j = await get('/modules/job'); job.value = j; if (j.running) watchJob(j.id) } catch { /* 没有模块管理功能（开发环境） */ }
})
</script>

<style scoped>
.mo-desc { max-width: 420px; white-space: normal; }
.mo-ver { white-space: normal; }
.mo-notes { height: auto; padding: 0; font-size: inherit; vertical-align: baseline; }
.mo-chk { align-self: center; font-size: 12.5px; }
.mo-note-l { margin: 0; padding-left: 18px; color: var(--text-2); line-height: 1.8; }
</style>
