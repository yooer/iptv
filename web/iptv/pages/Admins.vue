<template>
  <PageHeader title="账号安全" sub="管理后台管理员账号、防暴力破解 IP 封禁与登录审计日志" />

  <Tabs v-model="tab" :items="tabs" flush />

  <!-- 管理员列表 -->
  <Card v-show="tab === 'users'" title="管理员账号" icon="users" flush>
    <template #actions>
      <button type="button" class="btn pri sm" @click="openAdd">添加管理员</button>
    </template>
    <div class="tbl-wrap">
      <table class="tbl">
        <thead>
          <tr>
            <th>用户名</th>
            <th>状态</th>
            <th>两步验证 (2FA)</th>
            <th>更新时间</th>
            <th class="ar">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="u in users" :key="u.username">
            <td>
              <b class="mono">{{ u.username }}</b>
              <Badge v-if="u.username === me" kind="info" style="margin-left: 6px">当前</Badge>
            </td>
            <td>
              <StatusDot :level="u.enabled ? 'ok' : 'off'">{{ u.enabled ? '正常' : '已禁用' }}</StatusDot>
            </td>
            <td>
              <StatusDot :level="u.two_factor ? 'ok' : 'off'">{{ u.two_factor ? '已开启' : '未开启' }}</StatusDot>
            </td>
            <td class="faint">{{ u.updated_at ? datetime(u.updated_at) : '-' }}</td>
            <td class="ar">
              <div class="row-acts">
                <button type="button" class="btn sm" @click="openEdit(u)">改密码</button>
                <button
                  v-if="u.username !== me"
                  type="button"
                  class="btn sm"
                  @click="toggleEnable(u)"
                >{{ u.enabled ? '禁用' : '启用' }}</button>
                <ConfirmButton
                  v-if="u.username !== me && users.length > 1"
                  btn-class="btn sm danger"
                  :message="`确定删除管理员 ${u.username}？`"
                  :action="() => delUser(u.username)"
                >删除</ConfirmButton>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Card>

  <!-- IP 封禁防护 -->
  <Card v-show="tab === 'bans'" title="防破解与 IP 封禁" sub="连续登录失败 5 次自动封禁 30 分钟" icon="shield-lock" flush>
    <template #actions>
      <button type="button" class="btn sm" @click="banOpen = true; banIP = ''; banMin = 30; banErr = ''">手动封禁 IP</button>
    </template>
    <Empty v-if="!bans.length" icon="shield-lock" title="当前没有被封禁的 IP" sub="系统自动拦截暴力破解：10 分钟内连续失败 5 次将自动封禁 30 分钟" />
    <div v-else class="tbl-wrap">
      <table class="tbl">
        <thead>
          <tr>
            <th>IP 地址</th>
            <th>失败次数</th>
            <th>封禁原因</th>
            <th>剩余解封时间</th>
            <th class="ar">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="b in bans" :key="b.ip">
            <td class="mono"><b>{{ b.ip }}</b></td>
            <td>{{ b.fails || '-' }}</td>
            <td>{{ reasonText(b.reason) }}</td>
            <td>{{ Math.max(1, Math.ceil(b.remain_sec / 60)) }} 分钟</td>
            <td class="ar">
              <ConfirmButton btn-class="btn sm" :message="`确定解封 IP ${b.ip}？`" :action="() => unban(b.ip)">解封</ConfirmButton>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </Card>

  <!-- 登录日志 -->
  <Card v-show="tab === 'logs'" title="后台登录日志" sub="记录每次登录尝试的来源 IP、时间与结果（保留最近 1000 条）" icon="list" flush>
    <template #actions>
      <button type="button" class="btn sm" @click="loadLogs">刷新</button>
    </template>
    <Empty v-if="!logs.length" icon="list" title="暂无登录记录" />
    <div v-else class="tbl-wrap">
      <table class="tbl">
        <thead>
          <tr>
            <th>时间</th>
            <th>用户名</th>
            <th>来源 IP</th>
            <th>结果</th>
            <th>说明</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="l in logs" :key="l.id">
            <td class="faint">{{ datetime(l.ts) }}</td>
            <td class="mono">{{ l.username || '-' }}</td>
            <td class="mono"><b>{{ l.ip }}</b></td>
            <td>
              <StatusDot :level="l.ok ? 'ok' : 'fault'">{{ l.ok ? '成功' : '失败' }}</StatusDot>
            </td>
            <td class="faint">{{ reasonText(l.reason) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </Card>

  <!-- 添加 / 修改密码弹窗 -->
  <Modal v-model:open="userOpen" :title="editing ? `修改密码：${form.username}` : '添加管理员'">
    <form class="mform" @submit.prevent="saveUser">
      <div v-if="!editing" class="fld">
        <label>用户名</label>
        <input v-model.trim="form.username" class="inp" placeholder="2-32 个字符" autocomplete="off" />
      </div>
      <div class="fld">
        <label>{{ editing ? '新密码' : '密码' }}</label>
        <input v-model="form.password" type="password" class="inp" placeholder="至少 6 位" autocomplete="new-password" />
      </div>
      <div v-if="userErr" class="err-t">{{ userErr }}</div>
      <div class="mact">
        <button type="button" class="btn" @click="userOpen = false">取消</button>
        <button type="submit" class="btn pri" :disabled="userBusy">{{ userBusy ? '保存中...' : '保存' }}</button>
      </div>
    </form>
  </Modal>

  <!-- 手动封禁 IP 弹窗 -->
  <Modal v-model:open="banOpen" title="手动封禁 IP">
    <form class="mform" @submit.prevent="doBan">
      <div class="fld">
        <label>IP 地址</label>
        <input v-model.trim="banIP" class="inp mono" placeholder="如 192.168.1.100" />
      </div>
      <div class="fld">
        <label>封禁时长（分钟）</label>
        <input v-model.number="banMin" type="number" min="1" max="43200" class="inp num" />
      </div>
      <div v-if="banErr" class="err-t">{{ banErr }}</div>
      <div class="mact">
        <button type="button" class="btn" @click="banOpen = false">取消</button>
        <button type="submit" class="btn danger">确认封禁</button>
      </div>
    </form>
  </Modal>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { Badge, Card, ConfirmButton, Empty, Modal, PageHeader, StatusDot, Tabs, datetime, del, errText, get, post, put, session, toast, toastError } from '@zq/sdk'

const tabs = [
  { value: 'users', label: '管理员列表' },
  { value: 'bans', label: 'IP 封禁防护' },
  { value: 'logs', label: '登录日志' },
]
const tab = ref('users')
const me = computed(() => session.user?.username || session.user?.user || '')

const users = ref([])
const bans = ref([])
const logs = ref([])

async function loadUsers() {
  try {
    const r = await get('/admin/users')
    users.value = r.users || []
  } catch (e) { toastError(e) }
}
async function loadBans() {
  try {
    const r = await get('/admin/bans')
    bans.value = r.bans || []
  } catch (e) { toastError(e) }
}
async function loadLogs() {
  try {
    const r = await get('/admin/login-logs')
    logs.value = r.logs || []
  } catch (e) { toastError(e) }
}

watch(tab, (t) => {
  if (t === 'users') loadUsers()
  else if (t === 'bans') loadBans()
  else if (t === 'logs') loadLogs()
})
onMounted(loadUsers)

const userOpen = ref(false)
const editing = ref(false)
const userBusy = ref(false)
const userErr = ref('')
const form = reactive({ username: '', password: '' })

function openAdd() {
  editing.value = false
  form.username = ''
  form.password = ''
  userErr.value = ''
  userOpen.value = true
}
function openEdit(u) {
  editing.value = true
  form.username = u.username
  form.password = ''
  userErr.value = ''
  userOpen.value = true
}

async function saveUser() {
  userErr.value = ''
  userBusy.value = true
  try {
    if (editing.value) {
      await put('/admin/users/' + encodeURIComponent(form.username), { password: form.password })
      toast('密码已更新')
    } else {
      await post('/admin/users', { username: form.username, password: form.password })
      toast('管理员已添加')
    }
    userOpen.value = false
    loadUsers()
  } catch (e) {
    userErr.value = errText(e)
  } finally {
    userBusy.value = false
  }
}

async function toggleEnable(u) {
  try {
    await put('/admin/users/' + encodeURIComponent(u.username), { enabled: !u.enabled })
    toast(u.enabled ? '已禁用' : '已启用')
    loadUsers()
  } catch (e) { toastError(e) }
}

async function delUser(username) {
  await del('/admin/users/' + encodeURIComponent(username))
  toast('管理员已删除')
  loadUsers()
}

async function unban(ip) {
  await post('/admin/bans/unban', { ip })
  toast(`已解封 ${ip}`)
  loadBans()
}

const banOpen = ref(false)
const banIP = ref('')
const banMin = ref(30)
const banErr = ref('')
async function doBan() {
  banErr.value = ''
  try {
    await post('/admin/bans/ban', { ip: banIP.value, minutes: banMin.value })
    banOpen.value = false
    toast(`已封禁 ${banIP.value}`)
    loadBans()
  } catch (e) {
    banErr.value = errText(e)
  }
}

function reasonText(r) {
  const map = {
    success: '密码登录成功',
    success_2fa: '两步验证登录成功',
    setup: '首次安装激活',
    bad_credentials: '用户名或密码错误',
    bad_otp: '两步验证码错误',
    bad_token: '安装授权 Token 错误',
    ip_banned: 'IP 已被封禁拦截',
    disabled: '账号已被禁用',
    manual: '管理员手动封禁',
    bad_setup_token: '安装 Token 多次错误',
  }
  return map[r] || r || '-'
}
</script>

<style scoped>
.tbl-wrap { overflow-x: auto; }
.tbl { width: 100%; border-collapse: collapse; font-size: 13px; }
.tbl th, .tbl td { padding: 10px 16px; border-bottom: 1px solid var(--line); text-align: left; white-space: nowrap; }
.tbl th { color: var(--text-3); font-weight: 500; font-size: 12px; }
.tbl .ar { text-align: right; }
.row-acts { display: inline-flex; gap: 6px; }
.mform { display: flex; flex-direction: column; gap: 14px; }
.mform .fld { display: flex; flex-direction: column; gap: 6px; }
.mform .fld label { font-size: 13px; font-weight: 500; color: var(--text-2); }
.mact { display: flex; justify-content: flex-end; gap: 8px; }
</style>
