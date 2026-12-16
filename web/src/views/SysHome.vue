<template>
  <!-- 设置总览（系统 › 设置总览）：顶部一条设备信息（设备、版本、机器码、运行时长、云平台绑定；授权只在模块相关处显示），下面按分组列出各设置页的摘要卡片
       （一句话现状 + 状态），点卡片进入对应页面。数据取各页面自己的接口，打开时读一次，不轮询。 -->
  <PageHeader :title="$t('shome.title')" :hint="$t('shome.hint')" />

  <div class="card sh-dev">
    <span class="lk-ic big"><Icon name="router" :size="22" /></span>
    <div class="sh-dev-it"><span>{{ $t('shome.device') }}</span><b class="trunc">{{ deviceName }}</b></div>
    <div class="sh-dev-it"><span>{{ $t('shome.version') }}</span><b class="num" :title="buildTitle || null">{{ info.version || '—' }}<small v-if="info.commit" class="sh-up mono">{{ info.commit }}</small><small v-if="up.latest" class="sh-up">{{ $t('shome.can_up', { v: up.latest.version }) }}</small></b></div>
    <!-- IPTV 服务器模式（决定 2026-12-09）才显示工作模式；全能网关不变 -->
    <div v-if="info.mode === 'iptv'" class="sh-dev-it"><span>{{ $t('shome.mode') }}</span><b>{{ $t('shome.mode_iptv') }}<small class="sh-up">{{ $t('shome.mode_hint') }}</small></b></div>
    <div class="sh-dev-it"><span>{{ $t('dashboard.machine_code') }}</span><b class="mono">{{ info.machine_code || '—' }}</b></div>
    <div class="sh-dev-it"><span>{{ $t('shome.uptime') }}</span><b>{{ info.uptime ? duration(info.uptime) : '—' }}</b></div>
    <div class="sh-dev-it"><span>{{ $t('shome.cloud') }}</span><b class="trunc" :class="{ 'ok-t': lic.bound }">{{ lic.bound ? lic.device_name || $t('cloud.bound') : $t('cloud.unbound') }}</b></div>
  </div>

  <section v-for="g in groups" :key="g.key" class="sh-grp">
    <h4 class="sh-gt">{{ g.title }}</h4>
    <div class="lk-grid">
      <router-link v-for="c in g.cards" :key="c.to" :to="c.to" class="card lk-card">
        <span class="lk-ic"><Icon :name="c.icon" :size="18" /></span>
        <div class="lk-tx">
          <b>{{ c.title }}</b>
          <span class="lk-sum">{{ c.sum || '—' }}</span>
          <StatusDot v-if="c.st" :level="c.st[0]" class="lk-st">{{ c.st[1] }}</StatusDot>
        </div>
        <Icon name="chevron-right" :size="16" class="lk-go" />
      </router-link>
    </div>
  </section>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import Icon from '../components/Icon.vue'
import PageHeader from '../components/PageHeader.vue'
import StatusDot from '../components/StatusDot.vue'
import { get } from '../api'
import { bytes, duration, num, relTime } from '../format'
import { t, tm } from '../i18n'
import { live } from '../live'
import { session } from '../session'

// 各页面的数据（取不到的保持空对象，卡片显示“—”）
const info = ref({})
const basic = ref({})
const adv = ref({})
const hw = ref({})
const st = ref({})
const users = ref([])
const remote = ref({})
const push = ref({})
const lic = ref({})
const up = ref({})
const mods = ref([])
const power = ref({})
const backups = ref([])
const rooms = ref(null)
const load = (url, r) => get(url).then((v) => { r.value = v ?? r.value }).catch(() => {})
onMounted(() => Promise.all([
  load('/system/info', info), load('/system/basic', basic), load('/system/advanced', adv), load('/system/hardware', hw), load('/system/storage', st),
  load('/users', users), load('/system/remote', remote), load('/system/push', push), load('/system/license', lic), load('/system/upgrade', up),
  load('/modules/manage', mods), load('/system/power', power), load('/backups', backups), load('/rooms', rooms),
]))

// 版本悬停：提交号、构建时间
const buildTitle = computed(() => [info.value.commit && t('shell.commit', { v: info.value.commit }), info.value.build_time && t('shell.built', { v: String(info.value.build_time).replace('T', ' ').replace(/Z$/, ' UTC') })].filter(Boolean).join('\n'))
const deviceName = computed(() => [t('app.name'), info.value.model].filter(Boolean).join(' '))
const ghz = (mhz) => (mhz ? `${(mhz / 1000).toFixed(1)} GHz` : '')
const sep = (...a) => a.filter(Boolean).join(' · ')

const groups = computed(() => {
  const b = basic.value, tm0 = b.time || {}, bi = b.info || {}
  // 基础设置：主机名、时区、对时状态
  const ntpSt = tm0.ntp === false ? ['off', t('shome.ntp_off')] : tm0.sync_error ? ['warn', t('shome.ntp_fail')] : tm0.last_sync ? ['ok', t('shome.ntp_ok')] : null
  const basicCard = { to: '/system/basic', icon: 'toggle', title: t('menu.basic'), sum: sep(bi.hostname && t('shome.host', { v: bi.hostname }), tm0.zone && t('shome.zone', { v: tm0.zone })), st: ntpSt }
  // 高级设置：连接跟踪上限、改过的内核参数个数
  const a = adv.value
  const changed = (a.params || []).filter((p) => a.kernel && a.kernel[p.key] != null && a.kernel[p.key] !== p.default).length
  const ctP = (a.params || []).find((p) => p.sysctl === 'net.netfilter.nf_conntrack_max')
  const ctMax = (ctP && a.kernel?.[ctP.key]) ?? live.status.conns_max
  const advCard = { to: '/system/advanced', icon: 'tune', title: t('menu.advanced'), sum: sep(ctMax && t('shome.ct_max', { v: num(ctMax) }), a.params && t('shome.params_changed', { n: changed })),
    st: a.params ? (changed ? ['info', t('shome.custom')] : ['ok', t('shome.factory')]) : null }
  // 硬件信息：型号、处理器、内存、温度
  const h = hw.value, temp = live.status.cpu_temp
  const hwCard = { to: '/system/hardware', icon: 'cpu', title: t('menu.hardware'),
    sum: sep(h.board?.product, h.cpu?.cores && t('shome.cores', { n: h.cpu.cores, f: ghz(h.cpu.mhz) }), h.memory?.total && t('shome.mem', { v: bytes(h.memory.total) }), temp && t('shome.temp', { v: Math.round(temp) })),
    st: temp ? (temp >= 85 ? ['warn', t('shome.hot')] : ['ok', t('shome.hw_ok')]) : null }
  // 存储：硬盘、数据分区用量、保存档位、SMART
  const s = st.value
  const smart = (s.smart || [])[0]
  const smartSt = !smart ? null : smart.status === 'ok' ? ['ok', t('shome.smart_ok')] : smart.status === 'warn' ? ['warn', t('shome.smart_warn')] : smart.status === 'fail' ? ['fault', t('shome.smart_fail')] : ['off', t('shome.smart_unknown')]
  const stCard = { to: '/system/storage', icon: 'hdd', title: t('menu.storage'),
    sum: sep(s.disk && [bytes(s.disk.size), s.disk.ssd ? 'SSD' : 'HDD'].join(' '), s.data?.total && t('shome.data_used', { p: Math.round(s.data.percent) }), s.caps?.tier && t('shome.tier', { v: t('storage.tier_' + s.caps.tier) })), st: smartSt }
  // 账号：管理员个数、两步验证
  const admins = users.value.filter((u) => u.role === 'admin' && !u.disabled)
  const no2fa = admins.filter((u) => !u.two_factor).length
  const userCard = { to: '/system/users', icon: 'user-circle', title: t('menu.users'), sum: users.value.length ? sep(t('shome.accounts', { n: users.value.length, a: admins.length }), no2fa ? t('shome.no2fa', { n: no2fa }) : t('shome.all2fa')) : '',
    st: users.value.length ? (no2fa ? ['warn', t('shome.suggest_2fa')] : ['ok', t('shome.secure')]) : null }
  // 远程访问：云平台、外网管理、封禁
  const rs = remote.value.settings || {}
  const bans = (remote.value.bans || []).length
  const remoteCard = { to: '/system/remote', icon: 'remote', title: t('menu.remote'),
    sum: sep(lic.value.bound ? t('shome.cloud_bound') : t('shome.cloud_unbound'), remote.value.settings ? (rs.wan_enabled ? t('shome.wan_on', { p: rs.wan_port }) : t('shome.wan_off')) : ''),
    st: bans ? ['warn', t('shome.banned', { n: bans })] : remote.value.settings ? (rs.wan_enabled ? ['info', t('shome.wan_open')] : ['ok', t('shome.lan_only')]) : null }
  // 消息推送：总开关开着且有启用的接收方时列出接收方名称（最多 2 个）
  const ps = push.value.settings || {}, pst = push.value.stats || {}
  const pnames = (push.value.receivers || []).filter((r) => r.enabled).map((r) => r.name)
  const pon = ps.enabled && pnames.length > 0
  const pushCard = { to: '/system/notify', icon: 'send', title: t('menu.push'),
    sum: push.value.settings ? (pon ? sep(t('shome.push_to', { v: pnames.length > 2 ? t('ntf.push_more', { list: pnames.slice(0, 2).join('、'), n: pnames.length }) : pnames.join('、') }),
      pst.last_sent && t('shome.last_sent', { v: relTime(pst.last_sent) })) : t('shome.push_off')) : '',
    st: push.value.settings ? (!pon ? ['off', t('shome.disabled')] : pst.failed ? ['warn', t('shome.push_failed', { n: pst.failed })] : ['ok', t('shome.enabled')]) : null }
  // 授权：只列已授权的收费模块（IPTV 终身、TR-069 按台数），不显示时长类信息
  const l = lic.value
  const modTitle = (n) => { const m = (session.modules || []).find((x) => x.name === n) || mods.value.find((x) => x.name === n); return m ? tm(m, m.title) : n.toUpperCase() }
  const licMods = (l.modules || []).map((m) => modTitle(m.name) + (m.quota ? t('modules.lic_units', { n: num(m.quota) }) : ''))
  const licCard = { to: '/system/license', icon: 'license', title: t('menu.license'),
    sum: l.machine_code ? (licMods.length ? t('shome.lic_mods', { v: licMods.join('、') }) : t('shome.lic_none2')) : '',
    st: licMods.length ? (l.state === 'ok' ? ['ok', t('lic.state_ok')] : ['warn', t('lic.lease_bad2')]) : null }
  // 升级备份
  const u = up.value
  const lastBk = backups.value.length ? Math.max(...backups.value.map((x) => x.created || 0)) : 0
  const upCard = { to: '/system/upgrade', icon: 'up-circle', title: t('menu.upgrade'),
    sum: sep(u.version && t('shome.ver', { v: u.version }), u.latest ? t('shome.new_ver', { v: u.latest.version }) : u.version && t('shome.latest'), lastBk && t('shome.last_backup', { v: relTime(lastBk) })),
    st: u.version ? (u.latest ? ['info', t('shome.has_new')] : ['ok', t('shome.is_latest')]) : null }
  // 模块
  const inst = mods.value.filter((m) => m.installed)
  const upg = inst.filter((m) => m.upgradable).length
  const modCard = { to: '/system/modules', icon: 'package', title: t('menu.modules'),
    sum: inst.length ? t('shome.mods', { n: inst.length, list: inst.map((m) => m.title || m.name).join('、') }) : '',
    st: inst.length ? (upg ? ['info', t('shome.mods_up', { n: upg })] : ['ok', t('shome.mods_latest')]) : null }
  // 重启关机
  const sch = (power.value.schedules || []).filter((x) => x.enabled)
  const next = sch.map((x) => x.next).filter(Boolean).sort((x, y) => x - y)[0]
  const powerCard = { to: '/system/power', icon: 'power', title: t('menu.power'),
    sum: sep(info.value.uptime && t('shome.up_for', { v: duration(info.value.uptime) }), next && t('shome.next_run', { v: relTime(next) })),
    st: power.value.schedules ? (sch.length ? ['ok', t('shome.planned', { n: sch.length })] : ['off', t('shome.no_plan')]) : null }
  // 房间资料（基座 1.0.6，不在菜单里，从这里进）：房间数、楼栋数
  const ri = rooms.value?.items
  const nb = ri ? new Set(ri.map((r) => r.building).filter(Boolean)).size : 0
  const roomsCard = { to: '/system/rooms', icon: 'building', title: t('menu.rooms'), sum: ri ? (ri.length ? t('shome.rooms_sum', { n: ri.length, b: nb || 1 }) : t('shome.rooms_none')) : '',
    st: ri ? (ri.length ? ['ok', t('shome.rooms_hint')] : ['off', t('shome.rooms_hint')]) : null }
  return [
    { key: 'gen', title: t('menu.sec_general'), cards: [basicCard, advCard, hwCard, stCard, roomsCard] },
    { key: 'sec', title: t('shome.sec_access'), cards: [userCard, remoteCard, pushCard] },
    { key: 'maint', title: t('shome.sec_lic'), cards: [licCard, upCard, modCard, powerCard] },
  ]
})
</script>

<style scoped>
.sh-dev { display: flex; align-items: center; flex-wrap: wrap; gap: 12px 36px; padding: 16px 20px; margin-bottom: var(--sp-5, 20px); }
.sh-dev-it { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.sh-dev-it > span { font-size: var(--fs-12); color: var(--text-3); }
.sh-dev-it > b { font-size: var(--fs-14); font-weight: 600; white-space: nowrap; }
.sh-dev-it .ok-t { color: var(--ok); }
.sh-dev-it .warn-t { color: var(--warn); }
.sh-up { margin-left: 8px; font-size: var(--fs-12); font-weight: 500; color: var(--text-3); }
.sh-grp { margin-bottom: var(--sp-5, 20px); }
.sh-gt { margin: 0 0 10px; font-size: var(--fs-12); font-weight: 500; color: var(--text-3); }
.lk-ic.big { width: 42px; height: 42px; }
@media (max-width: 760px) {
  .sh-dev { gap: 10px 24px; padding: 14px 16px; }
}
</style>
