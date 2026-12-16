<template>
  <div class="zq-shell">
    <!-- 左侧菜单栏：桌趣风格，左上角 LOGO 为“桌”字，菜单四字中文对齐 -->
    <aside class="zq-side" aria-label="主导航">
      <router-link to="/status" class="zq-side-brand" aria-label="桌趣 IPTV 调度中心">
        <span class="zq-logo-box">桌</span>
        <span class="zq-logo-name">IPTV 调度</span>
      </router-link>
      <nav class="zq-side-nav">
        <button
          v-for="item in navItems"
          :key="item.to"
          type="button"
          class="zq-side-it"
          :class="{ on: isActive(item.to) }"
          @click="router.push(item.to)"
        >
          <Icon :name="item.icon" :size="18" />
          <span class="zq-side-lbl">{{ item.label }}</span>
        </button>
      </nav>
      <div class="zq-side-foot">
        <button
          type="button"
          class="zq-side-it"
          :class="{ on: isActive('/settings') }"
          @click="router.push('/settings')"
        >
          <Icon name="settings" :size="18" />
          <span class="zq-side-lbl">服务设置</span>
        </button>
      </div>
    </aside>

    <!-- 顶栏：页面标题 + 主题切换 + 账号与两步验证 -->
    <header class="zq-top">
      <button type="button" class="icon-btn zq-menu-btn" aria-label="菜单" @click="sheetOpen = true">
        <Icon name="list" />
      </button>
      <h1 class="zq-title">
        <span class="grp">IPTV 调度</span><span class="sl">/</span>{{ currentLabel }}
      </h1>
      <div class="grow" />
      <div class="zq-tb">
        <button type="button" class="icon-btn zq-theme-btn" :title="dark ? '切换到浅色' : '切换到深色'" @click="toggleTheme">
          <Icon :name="dark ? 'sun' : 'moon'" />
        </button>
        <div ref="userEl" class="zq-user-wrap">
          <button type="button" class="zq-user" :aria-expanded="userOpen" aria-haspopup="menu" @click="userOpen = !userOpen">
            <span class="zq-avatar">{{ avatarChar }}</span>
            <span class="zq-uname">{{ userName }}</span>
            <Icon name="chevron-down" :size="16" />
          </button>
          <div v-if="userOpen" class="pop zq-user-pop" role="menu">
            <div class="zq-user-h">
              <span class="zq-avatar">{{ avatarChar }}</span>
              <span class="zq-user-hx">
                <b class="trunc">{{ userName }}</b>
                <small>{{ session.user?.configured ? '已启用密码保护' : '免登录模式（局域网）' }}</small>
              </span>
            </div>
            <div class="pop-sep" />
            <button type="button" class="pop-it" role="menuitem" @click="openAccount">
              <Icon name="lock" :size="16" />{{ session.user?.configured ? '修改账号密码' : '设置账号密码' }}
            </button>
            <button type="button" class="pop-it" role="menuitem" @click="openTfa">
              <Icon name="shield-lock" :size="16" />
              <span class="grow">两步验证 (2FA)</span>
              <span class="zq-tfa-st" :class="{ on: session.user?.two_factor }">
                {{ session.user?.two_factor ? '已开启' : '未开启' }}
              </span>
            </button>
            <button type="button" class="pop-it" role="menuitem" @click="toggleTheme(); userOpen = false">
              <Icon :name="dark ? 'sun' : 'moon'" :size="16" />{{ dark ? '浅色主题' : '深色主题' }}
            </button>
            <template v-if="session.user?.configured">
              <div class="pop-sep" />
              <button type="button" class="pop-it danger" role="menuitem" @click="logout">
                <Icon name="logout" :size="16" />退出登录
              </button>
            </template>
          </div>
        </div>
      </div>
    </header>

    <!-- 手机端底部菜单抽屉 -->
    <div v-if="sheetOpen" class="zq-sheet-bg" @click.self="sheetOpen = false">
      <div class="zq-sheet">
        <div class="zq-sheet-h">
          <b>IPTV 调度中心</b>
          <button type="button" class="icon-btn" @click="sheetOpen = false"><Icon name="x" /></button>
        </div>
        <div class="zq-sheet-list">
          <button
            v-for="item in [...navItems, { to: '/settings', label: '服务设置', icon: 'settings' }]"
            :key="item.to"
            type="button"
            class="zq-sheet-it"
            :class="{ on: isActive(item.to) }"
            @click="router.push(item.to); sheetOpen = false"
          >
            <Icon :name="item.icon" :size="20" />
            <span>{{ item.label }}</span>
          </button>
        </div>
      </div>
    </div>

    <main class="zq-main">
      <div class="zq-page">
        <router-view />
      </div>
    </main>

    <!-- 账号与密码设置弹窗 -->
    <Modal v-model:open="accOpen" :title="session.user?.configured ? '修改账号密码' : '设置账号密码'">
      <form class="zq-mform" @submit.prevent="saveAccount">
        <div v-if="session.user?.configured" class="fld">
          <label>当前密码</label>
          <input v-model="acc.current" type="password" class="inp" placeholder="输入当前密码" autocomplete="current-password" />
        </div>
        <div class="fld">
          <label>管理员用户名</label>
          <input v-model.trim="acc.username" type="text" class="inp" placeholder="2-32 个字符，如 admin" autocomplete="username" />
        </div>
        <div class="fld">
          <label>新密码</label>
          <input v-model="acc.password" type="password" class="inp" placeholder="至少 6 位" autocomplete="new-password" />
        </div>
        <div v-if="accErr" class="err-t">{{ accErr }}</div>
        <div class="zq-mact">
          <button type="button" class="btn" @click="accOpen = false">取消</button>
          <button type="submit" class="btn pri" :disabled="accBusy">{{ accBusy ? '保存中...' : '保存' }}</button>
        </div>
      </form>
    </Modal>

    <!-- 两步验证 (2FA) 弹窗 -->
    <Modal v-model:open="tfaOpen" title="两步验证 (TOTP 2FA)">
      <div v-if="!session.user?.configured" class="zq-mform">
        <Note kind="warn">请先设置管理员账号和密码，然后再开启两步验证。</Note>
        <div class="zq-mact">
          <button type="button" class="btn pri" @click="tfaOpen = false; openAccount()">去设置账号密码</button>
        </div>
      </div>

      <div v-else-if="tfaRecovery.length" class="zq-mform">
        <Note kind="ok">两步验证已开启！请妥善保存以下一次性恢复码（每个仅可用一次）：</Note>
        <div class="tfa-codes">
          <code v-for="c in tfaRecovery" :key="c">{{ c }}</code>
        </div>
        <div class="zq-mact">
          <button type="button" class="btn pri" @click="tfaOpen = false; tfaRecovery = []">我已保存</button>
        </div>
      </div>

      <form v-else-if="session.user?.two_factor" class="zq-mform" @submit.prevent="disableTfa">
        <Note kind="info">当前账号已开启两步验证。如需关闭，请输入当前密码确认。</Note>
        <div class="fld">
          <label>当前密码</label>
          <input v-model="tfaPass" type="password" class="inp" placeholder="输入当前密码" />
        </div>
        <div v-if="tfaErr" class="err-t">{{ tfaErr }}</div>
        <div class="zq-mact">
          <button type="button" class="btn" @click="tfaOpen = false">取消</button>
          <button type="submit" class="btn danger" :disabled="tfaBusy">{{ tfaBusy ? '处理中...' : '关闭两步验证' }}</button>
        </div>
      </form>

      <form v-else class="zq-mform" @submit.prevent="enableTfa">
        <Note kind="info">使用手机验证器 App（如 Google Authenticator、Microsoft Authenticator）扫描二维码或输入密钥，再填写 6 位动态码完成绑定。</Note>
        <div v-if="tfaUri" class="tfa-qr-wrap">
          <QrCode :text="tfaUri" :size="168" />
          <div class="tfa-secret">密钥：<code class="mono">{{ tfaSecret }}</code></div>
        </div>
        <div class="fld">
          <label>6 位动态验证码</label>
          <input v-model.trim="tfaCode" type="text" inputmode="numeric" maxlength="6" class="inp mono" placeholder="000000" />
        </div>
        <div v-if="tfaErr" class="err-t">{{ tfaErr }}</div>
        <div class="zq-mact">
          <button type="button" class="btn" @click="tfaOpen = false">取消</button>
          <button type="submit" class="btn pri" :disabled="tfaBusy || tfaCode.length !== 6">{{ tfaBusy ? '验证中...' : '验证并开启' }}</button>
        </div>
      </form>
    </Modal>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import Note from '../components/Note.vue'
import QrCode from '../components/QrCode.vue'
import { post } from '../api'
import { dark, toggleTheme } from '../theme'
import { session, setSession } from '../session'
import { errText } from '../i18n'
import { toast } from '../toast'

const router = useRouter()
const route = useRoute()

const navItems = [
  { to: '/status', label: '运行状态', icon: 'tv-pulse' },
  { to: '/channels', label: '频道管理', icon: 'tv' },
  { to: '/uplinks', label: '上联线路', icon: 'link' },
  { to: '/epg', label: '节目菜单', icon: 'calendar' },
  { to: '/cf', label: '优选节点', icon: 'world' },
]

const isActive = (p) => route.path === p || route.path === '/m/iptv' + p

const currentLabel = computed(() => {
  const all = [...navItems, { to: '/settings', label: '服务设置' }]
  return all.find((x) => isActive(x.to))?.label || '运行状态'
})

const userName = computed(() => session.user?.user || 'admin')
const avatarChar = computed(() => (userName.value[0] || 'A').toUpperCase())

const tip = ref(null)
function tipOn(e, text) {
  const r = e.currentTarget.getBoundingClientRect()
  tip.value = { text, y: r.top + r.height / 2 }
}
function tipOff() {
  tip.value = null
}

const sheetOpen = ref(false)
const userOpen = ref(false)
const userEl = ref(null)
function onDocClick(e) {
  if (userOpen.value && userEl.value && !userEl.value.contains(e.target)) {
    userOpen.value = false
  }
}

onMounted(() => {
  document.body.classList.add('zq-app')
  document.addEventListener('click', onDocClick)
})
onBeforeUnmount(() => {
  document.body.classList.remove('zq-app')
  document.removeEventListener('click', onDocClick)
})

// 账号密码弹窗
const accOpen = ref(false)
const accBusy = ref(false)
const accErr = ref('')
const acc = reactive({ current: '', username: '', password: '' })

function openAccount() {
  userOpen.value = false
  accErr.value = ''
  acc.current = ''
  acc.username = session.user?.user || 'admin'
  acc.password = ''
  accOpen.value = true
}

async function saveAccount() {
  accErr.value = ''
  accBusy.value = true
  try {
    const sv = await post('/auth/account', {
      current_password: acc.current,
      username: acc.username,
      password: acc.password,
    })
    setSession(sv)
    accOpen.value = false
    toast('账号密码已保存')
  } catch (e) {
    accErr.value = errText(e)
  } finally {
    accBusy.value = false
  }
}

// 两步验证 (2FA) 弹窗
const tfaOpen = ref(false)
const tfaBusy = ref(false)
const tfaErr = ref('')
const tfaUri = ref('')
const tfaSecret = ref('')
const tfaCode = ref('')
const tfaPass = ref('')
const tfaRecovery = ref([])

async function openTfa() {
  userOpen.value = false
  tfaErr.value = ''
  tfaCode.value = ''
  tfaPass.value = ''
  tfaRecovery.value = []
  tfaUri.value = ''
  tfaSecret.value = ''
  tfaOpen.value = true
  if (session.user?.configured && !session.user?.two_factor) {
    try {
      const r = await post('/auth/totp/setup', {})
      tfaUri.value = r.uri
      tfaSecret.value = r.secret
    } catch (e) {
      tfaErr.value = errText(e)
    }
  }
}

async function enableTfa() {
  tfaErr.value = ''
  tfaBusy.value = true
  try {
    const r = await post('/auth/totp/enable', { code: tfaCode.value })
    tfaRecovery.value = r.recovery_codes || []
    setSession({ ...session.user, two_factor: true })
    toast('两步验证已开启')
  } catch (e) {
    tfaErr.value = errText(e)
  } finally {
    tfaBusy.value = false
  }
}

async function disableTfa() {
  tfaErr.value = ''
  tfaBusy.value = true
  try {
    await post('/auth/totp/disable', { password: tfaPass.value })
    setSession({ ...session.user, two_factor: false })
    tfaOpen.value = false
    toast('两步验证已关闭')
  } catch (e) {
    tfaErr.value = errText(e)
  } finally {
    tfaBusy.value = false
  }
}

async function logout() {
  userOpen.value = false
  try {
    await post('/auth/logout', {})
  } catch { /* 忽略 */ }
  setSession(null)
  router.replace('/login')
}
</script>

<style scoped>
.zq-shell {
  --side-w: 152px;
}
.zq-side {
  position: fixed;
  inset: 0 auto 0 0;
  z-index: 30;
  width: var(--side-w);
  display: flex;
  flex-direction: column;
  background: var(--rail-bg);
  border-right: 1px solid var(--line);
}
.zq-side-brand {
  height: var(--top-h);
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 14px;
  border-bottom: 1px solid var(--line);
  text-decoration: none;
  color: var(--text);
}
.zq-logo-box {
  width: 30px;
  height: 30px;
  border-radius: 8px;
  background: var(--accent);
  color: #fff;
  display: grid;
  place-items: center;
  font-size: 16px;
  font-weight: 700;
  flex-shrink: 0;
}
.zq-logo-name {
  font-size: 14px;
  font-weight: 700;
  letter-spacing: 0.5px;
  white-space: nowrap;
}
.zq-side-nav {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 10px;
  overflow-y: auto;
}
.zq-side-foot {
  padding: 10px;
  border-top: 1px solid var(--line);
}
.zq-side-it {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  height: 38px;
  padding: 0 12px;
  border: 0;
  border-radius: var(--r-md);
  background: transparent;
  color: var(--text-2);
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.12s, color 0.12s;
}
.zq-side-it:hover {
  background: var(--surface-3);
  color: var(--text);
}
.zq-side-it.on {
  background: color-mix(in srgb, var(--accent) 12%, transparent);
  color: var(--accent);
  font-weight: 600;
}
.zq-side-lbl {
  width: 4em;
  text-align: justify;
  text-align-last: justify;
  white-space: nowrap;
}
.zq-top {
  left: var(--side-w);
}
.zq-main {
  margin-left: var(--side-w);
}
@media (max-width: 768px) {
  .zq-side {
    display: none;
  }
  .zq-top {
    left: 0;
  }
  .zq-main {
    margin-left: 0;
  }
}
.zq-page {
  max-width: 1400px;
  margin: 0 auto;
  padding: 20px 24px 48px;
}
.zq-mform {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.zq-mform .fld {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.zq-mform .fld label {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-2);
}
.zq-mact {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
}
.tfa-qr-wrap {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 10px 0;
}
.tfa-secret {
  font-size: 12px;
  color: var(--text-3);
}
.tfa-codes {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  padding: 10px;
  border-radius: var(--r-md);
  background: var(--surface-2);
  font-family: var(--mono);
  font-size: 13px;
  text-align: center;
}
.zq-sheet-bg {
  position: fixed;
  inset: 0;
  z-index: 50;
  background: rgba(0, 0, 0, 0.45);
  display: flex;
  align-items: flex-end;
}
.zq-sheet {
  width: 100%;
  background: var(--surface);
  border-radius: 16px 16px 0 0;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.zq-sheet-h {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.zq-sheet-list {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
}
.zq-sheet-it {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--r-md);
  border: 1px solid var(--line);
  background: var(--surface-2);
  color: var(--text);
  font-size: 14px;
}
.zq-sheet-it.on {
  border-color: var(--accent);
  color: var(--accent);
}
</style>
