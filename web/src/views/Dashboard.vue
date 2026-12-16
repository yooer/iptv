<template>
  <!-- 网络概览（首页）：标题区（场所名、运行时长、更新时间、实时 / 今日 / 近 7 天、编辑布局）；下面是一组可以调整顺序、显示 / 隐藏的卡片：
       默认顺序（需求《部分修改2》）：关键指标；接口状态 + 系统信息；网络拓扑；外网健康 + 终端体验（路由系统的独立卡片 widgets.cards）；实时吞吐 + 告警动态；协议流量；
       （保存过布局的账号按自己的布局，不受默认顺序影响）；并排的两张卡片一样高，内容超出时在卡片里滚动（见样式里的“并排卡片”）；
       系统指标和模块首页卡片（路由系统的外网、内网、网口、DHCP，与关键指标重复）默认隐藏，可在“编辑布局”里显示；
       所以长时间掉线的线路在标题区下面常驻红色横幅（有掉线时出现，不受布局影响），DHCP 剩余地址放在关键指标里，
       CPU 温度和核数、负载、内存已用 / 总量、连接上限写在关键指标的说明行。
       布局按账号保存在设备上（/api/ui/prefs/home.layout），没有保存过的用默认布局；相邻的两个半宽卡片排成一行。 -->
  <div class="page-h">
    <div class="db-hd">
      <h2>{{ $t('home.title') }}</h2>
      <p v-if="!edit">{{ siteName }}<template v-if="st.uptime"> · {{ $t('home.uptime', { t: duration(st.uptime) }) }}</template> · {{ updatedText }}</p>
      <p v-else class="db-ed-hint"><Icon name="info-circle" :size="14" />{{ canDrag ? $t('home.layout_hint') : $t('home.layout_hint_m') }}</p>
    </div>
    <div class="hdr-actions">
      <template v-if="!edit">
        <Seg v-if="canHist" v-model="range" :options="[{ value: 'live', label: $t('home.r_live') }, { value: 'today', label: $t('home.r_today') }, { value: '7d', label: $t('home.r_7d') }]" />
        <button type="button" class="btn db-ed-btn" :disabled="!layoutReady" @click="startEdit"><Icon name="edit" :size="15" /><span>{{ $t('home.edit_layout') }}</span></button>
      </template>
      <template v-else>
        <button type="button" class="btn ghost" @click="resetDraft"><Icon name="restore" :size="15" />{{ $t('home.reset_layout') }}</button>
        <button type="button" class="btn" :disabled="saving" @click="cancelEdit">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn pri" :class="{ busy: saving }" :disabled="saving" @click="saveLayout">{{ $t('common.save') }}</button>
      </template>
    </div>
  </div>

  <!-- 模块的首页卡片脚本下载失败（网关换了证书、网络中断）：提示刷新，不让卡片悄悄消失 -->
  <div v-if="modFailed && !edit" class="db-alarms">
    <Note kind="bad" :title="$t('loadfail.title')">{{ $t('loadfail.sub') }}
      <template #actions><button type="button" class="btn sm" @click="reloadPage()"><Icon name="refresh" :size="14" />{{ $t('loadfail.refresh') }}</button></template>
    </Note>
  </div>
  <!-- 长时间掉线的线路（路由系统线路监控的告警，live.summary.alarms）：常驻横幅 -->
  <div v-if="lineAlarms.length && !edit" class="db-alarms">
    <Note v-for="a in lineAlarms" :key="a.name" kind="bad" icon="alert-triangle" :title="a.text">
      <template #actions><router-link to="/m/router/monitor" class="btn sm">{{ $t('home.line_alarm_view') }}<Icon name="chevron-right" :size="14" /></router-link></template>
    </Note>
  </div>

  <div v-if="layoutReady" class="db-blocks" :class="{ editing: edit }">
    <div v-for="row in rows" :key="row.map((b) => b.id).join('+')" :class="row.length > 1 ? 'db-pair' : 'db-solo'"
      :style="row.length > 1 ? { gridTemplateColumns: row.map((b) => `minmax(0, ${b.w}fr)`).join(' ') } : null">
      <section v-for="b in row" :key="b.id" class="db-blk" :class="edit ? dropCls(b, row.length > 1) : ''" :data-blk="b.id"
        :draggable="edit && canDrag ? 'true' : null" :aria-label="edit ? b.title : null"
        @dragstart="edit && onDragStart($event, b)" @dragover="edit && onDragOver($event, b, row.length > 1)" @dragleave="edit && onDragLeave(b)"
        @drop="edit && onDrop($event)" @dragend="edit && resetDrag()">
        <!-- 编辑模式：卡片上方的工具条（拖动把手、名称、上移、下移、隐藏） -->
        <div v-if="edit" class="db-ed-bar">
          <Icon v-if="canDrag" name="grip" :size="16" class="db-grip" :title="$t('home.drag')" />
          <b class="trunc">{{ b.title }}</b>
          <span class="grow" />
          <button type="button" class="icon-btn sm" :disabled="b.first" :title="$t('home.move_up')" :aria-label="$t('home.move_up') + ' ' + b.title" @click="move(b, -1)"><Icon name="arrow-up" :size="15" /></button>
          <button type="button" class="icon-btn sm" :disabled="b.last" :title="$t('home.move_down')" :aria-label="$t('home.move_down') + ' ' + b.title" @click="move(b, 1)"><Icon name="arrow-down" :size="15" /></button>
          <button type="button" class="btn sm ghost" :aria-label="$t('home.hide_card') + ' ' + b.title" @click="hideBlk(b)"><Icon name="eye-off" :size="14" />{{ $t('home.hide_card') }}</button>
        </div>
        <div class="db-blk-c" :inert="edit || null">
          <!-- 关键指标 -->
          <div v-if="b.id === 'kpi'" class="stats rich" :class="{ 'db-kpi6': dhcp }">
            <StatCard :dot="wanCard.dot" :label="$t('home.wan_lines')" :value="wanCard.value" :unit="wanCard.unit" :to="hasRouter ? '/m/router/monitor' : null">
              <Badge v-if="wanCard.tag" :kind="wanCard.tagKind">{{ wanCard.tag }}</Badge><template v-else>&nbsp;</template>
            </StatCard>
            <StatCard v-if="!iptvServer" icon="device-desktop" :label="$t('home.terminals')" :value="terminals ?? '-'" :to="hasRouter ? '/m/router/clients' : null">
              <template v-if="termDiff != null">
                <span :class="termDiff > 0 ? 'up-t' : termDiff < 0 ? 'down-t' : ''"><Icon v-if="termDiff" :name="termDiff > 0 ? 'trend-up' : 'arrow-down'" :size="13" />{{ termDiff ? ' ' + Math.abs(termDiff) : '' }}</span>
                {{ termDiff ? $t('home.vs_hour') : $t('home.same_hour') }}
              </template>
              <template v-else>&nbsp;</template>
            </StatCard>
            <StatCard icon="arrows-up-down" :label="$t('dashboard.conns_l')" :value="numVal(st.conns)" :unit="numUnit(st.conns)" :variant="connLevel" to="/system/load"
              :meta="joinMeta(st.conns_max ? $t('home.conns_max', { v: fmtNum(st.conns_max) }) : '', peak.conns ? $t('home.peak', { v: fmtNum(peak.conns.v), t: peak.conns.t }) : '')" />
            <StatCard icon="cpu" :label="st.cpu_cores ? $t('home.cpu_cores', { n: st.cpu_cores }) : 'CPU'" :value="st.cpu_percent ?? '-'" unit="%" :variant="hot(st.cpu_percent)" :bar="st.cpu_percent || 0" to="/system/load"
              :meta="joinMeta(st.cpu_temp ? $t('dashboard.temp', { v: Math.round(st.cpu_temp) }) : '', st.load ? $t('home.load1', { v: st.load[0] }) : '')" />
            <StatCard icon="server" :label="$t('dashboard.memory_l')" :value="memPct" unit="%" :variant="hot(memPct)" :bar="memPct" to="/system/load"
              :meta="st.mem_total ? `${bytes(st.mem_used)} / ${bytes(st.mem_total)}` : ' '" />
            <!-- DHCP 剩余地址（路由系统各地址池合计）：悬停整块变主色浅底（需求文档 3.1） -->
            <StatCard v-if="dhcp" icon="server" :label="$t('home.dhcp_free')" :value="fmtNum(dhcp.free)" :variant="dhcp.variant" to="/m/router/dhcp" fill-hover
              :bar="dhcp.pct" :meta="$t('home.dhcp_meta', { total: fmtNum(dhcp.total), p: dhcp.pct })" />
          </div>

          <!-- 模块首页卡片（路由系统：长时间掉线提示 + 外网状态、WAN、LAN、物理网口、DHCP） -->
          <component :is="b.comp" v-else-if="b.comp" />

          <!-- 系统指标 -->
          <div v-else-if="b.id === 'metrics'" class="stats rich">
            <StatCard icon="arrows-up-down" :label="$t('dashboard.wan_rate')" :value="live.measured ? rateNum(live.wan.rx) : '-'" :unit="live.measured ? rateUnit(live.wan.rx) : ''">
              {{ $t('dashboard.up') }} <b class="num">{{ live.measured ? rate(live.wan.tx) : '-' }}</b><template v-if="peak.rx"> · {{ $t('home.peak', { v: rate(peak.rx.v), t: peak.rx.t }) }}</template>
            </StatCard>
            <StatCard icon="cpu" :label="$t('dashboard.cpu_usage', { n: st.cpu_cores || '-' })" :value="st.cpu_percent ?? '-'" unit="%" :variant="hot(st.cpu_percent)" :bar="st.cpu_percent || 0"
              :meta="joinMeta(st.cpu_temp ? $t('dashboard.temp', { v: Math.round(st.cpu_temp) }) : '', peak.cpu ? $t('home.peak', { v: Math.round(peak.cpu.v) + '%', t: peak.cpu.t }) : '')" />
            <StatCard icon="server" :label="$t('dashboard.memory_l')" :value="memPct" unit="%" :variant="hot(memPct)" :bar="memPct"
              :meta="joinMeta(st.mem_total ? `${bytes(st.mem_used)} / ${bytes(st.mem_total)}` : '', peak.mem ? $t('home.peak_s', { v: Math.round(peak.mem.v) + '%' }) : '')" />
            <StatCard icon="gauge" :label="$t('dashboard.load1')" :value="st.load?.[0] ?? '-'" :bar="loadPct" :variant="hot(loadPct)"
              :meta="st.load ? $t('home.load_5_15', { a: st.load[1], b: st.load[2] }) : ' '" />
            <StatCard icon="activity" :label="$t('dashboard.conns_l')" :value="numVal(st.conns)" :unit="numUnit(st.conns)" :variant="connLevel" :bar="connPct" to="/system/load"
              :meta="joinMeta($t('dashboard.conns_max', { max: st.conns_max ? fmtNum(st.conns_max) : '-' }), peak.conns ? $t('home.peak', { v: fmtNum(peak.conns.v), t: peak.conns.t }) : '')" />
          </div>

          <!-- 接口状态：路由系统提供的网口卡片（带承载网络、故障标红和悬停详情）；没装路由系统时显示物理网口 -->
          <div v-else-if="b.id === 'ports'" class="card">
            <div v-if="portsWidget" class="card-b"><component :is="portsWidget" /></div>
            <template v-else>
              <div class="card-h"><div><h3><Icon name="rj45" :size="16" />{{ $t('dashboard.ports_state') }}</h3></div></div>
              <div class="card-b">
                <Empty v-if="!live.ports.length" small icon="rj45" :title="$t('dashboard.no_ports')" />
                <NicStrip v-else>
                  <NicPort v-for="p in live.ports" :key="p.name" :name="p.name" :link="p.link" :speed="p.speed" :media="p.media" :active="p.link && (p.rx + p.tx) > 0"
                    :role="ifaceLabel(p.iface)" :role-kind="p.role === 'wan' ? 'warn' : p.role === 'lan' ? 'acc' : ''" />
                </NicStrip>
              </div>
            </template>
          </div>

          <!-- 系统信息：紧凑的两列键值（卡片窄于 440px 时一列）：主板、CPU、内存、硬盘、系统、内核、基座版本、运行时长两两一行，
               机器码、已装模块占整行；主机名不再显示（拓扑的网关节点有）。硬件摘要来自 /system/info 的 hw（读不到的项不显示） -->
          <div v-else-if="b.id === 'sys'" class="card">
            <div class="card-h"><div><h3><Icon name="server" :size="16" />{{ $t('dashboard.sysinfo') }}</h3></div></div>
            <div class="card-b db-si-w">
              <dl class="db-si">
                <div v-for="it in sysItems" :key="it.k" :class="{ w2: it.w2 }">
                  <dt>{{ it.label }}</dt>
                  <dd :class="it.cls" :title="it.tip || it.value">{{ it.value }}</dd>
                </div>
                <div class="w2"><dt>{{ $t('dashboard.machine_code') }}</dt>
                  <dd class="db-mc"><span class="mono">{{ info.machine_code || info.machine_code_error || '-' }}</span><CopyButton v-if="info.machine_code" :text="info.machine_code" /></dd>
                </div>
                <div class="w2"><dt>{{ $t('dashboard.installed_modules') }}</dt>
                  <dd class="db-mods">
                    <Badge v-for="m in session.modules" :key="m.name" :kind="m.paid ? 'acc' : ''">{{ tm(m, m.title) }}</Badge>
                    <span v-if="!session.modules.length" class="faint">{{ session.modulesLoaded ? $t('common.none') : '…' }}</span>
                  </dd>
                </div>
              </dl>
            </div>
          </div>

          <!-- 实时吞吐（外网合计；今日、近 7 天为负载监控的历史） -->
          <div v-else-if="b.id === 'throughput'" class="card">
            <div class="card-h">
              <div><h3><Icon name="chart-line" :size="16" />{{ $t('home.throughput') }}</h3></div>
              <div class="hd-r db-legend">
                <span><i class="dn" />{{ $t('dashboard.down') }}</span><span><i class="upl" />{{ $t('dashboard.up') }}</span>
                <span class="faint">{{ $t('home.every_' + range) }}</span>
              </div>
            </div>
            <div class="card-b">
              <div class="db-live">
                <div><span>{{ range === 'live' ? $t('dashboard.down') : $t('home.peak_down') }}</span><b class="num"><TweenText :text="range === 'live' && !live.measured ? '-' : rate(range === 'live' ? live.wan.rx : peak.rx?.v || 0)" /></b></div>
                <div><span>{{ range === 'live' ? $t('dashboard.up') : $t('home.peak_up') }}</span><b class="num"><TweenText :text="range === 'live' && !live.measured ? '-' : rate(range === 'live' ? live.wan.tx : peak.tx?.v || 0)" /></b></div>
                <div v-if="todayBytes != null"><span>{{ $t('home.today_total') }}</span><b class="num"><TweenText :text="bytes(todayBytes)" /></b></div>
              </div>
              <ApexChart type="area" :height="230" :series="chartSeries" :options="chartOptions" />
            </div>
          </div>

          <!-- 告警动态 -->
          <div v-else-if="b.id === 'alerts'" class="card">
            <div class="card-h">
              <div><h3><Icon name="bell" :size="16" />{{ $t('home.alerts') }}</h3></div>
              <router-link to="/logs/alert" class="db-more">{{ $t('home.all_alerts') }}</router-link>
            </div>
            <div class="card-b">
              <Empty v-if="alertsLoaded && !alerts.length" small icon="bell" :title="$t('ntf.none')" :sub="$t('ntf.none_sub')" />
              <ul v-else class="db-tl">
                <li v-for="e in alerts" :key="e.id">
                  <span class="db-tl-t num">{{ shortTime(e.ts) }}</span>
                  <span class="db-tl-ic" :class="alertTone(e)"><Icon :name="alertIcon(e)" :size="14" /></span>
                  <span class="db-tl-tx"><b class="trunc">{{ alertType(e) }}</b><small class="trunc" :title="alertDesc(e)">{{ alertDesc(e) }}</small></span>
                </li>
              </ul>
            </div>
          </div>

          <!-- 网络拓扑：外网线路 → 网关 → 内网 / VLAN → 在线终端；装了 IPTV 时 IPTV 上联挂在外网一侧（交换机、AP 等网络设备以后接入） -->
          <div v-else-if="b.id === 'topo'" class="card">
            <div class="card-h">
              <div><h3><Icon name="sitemap" :size="16" />{{ $t('home.topo') }}</h3></div>
              <div class="hd-r db-legend">
                <span><span class="dot ok" />{{ $t('home.lv_ok') }}</span><span><span class="dot warn" />{{ $t('home.lv_warn') }}</span><span><span class="dot bad" />{{ $t('home.lv_bad') }}</span>
                <span class="faint">{{ $t('home.topo_tip') }}</span>
              </div>
            </div>
            <div class="card-b"><NetTopo :columns="topo.columns" :nodes="topo.nodes" :edges="topo.edges" /></div>
          </div>

          <!-- 外网健康（路由系统线路监控） -->
          <HomeWanHealth v-else-if="b.id === 'wanhealth'" />

          <!-- 模块提供的流量区域（路由系统：协议流量分布 + 按协议筛选的速率曲线） -->
          <component :is="traffic" v-else-if="b.id === 'traffic'" />
        </div>
      </section>
    </div>
    <Empty v-if="!edit && !rows.length" icon="dashboard" :title="$t('home.all_hidden')" />

    <!-- 编辑模式：已隐藏的卡片，点“显示”放回原来的位置 -->
    <div v-if="edit && hiddenBlocks.length" class="card db-tray">
      <div class="card-h"><div><h3><Icon name="eye-off" :size="16" />{{ $t('home.hidden_tag') }}</h3></div></div>
      <div class="card-b db-tray-l">
        <button v-for="b in hiddenBlocks" :key="b.id" type="button" class="btn sm" @click="showBlk(b)"><Icon name="eye" :size="14" />{{ b.title }}</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, markRaw, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { loadModule } from '../modload'
import { reloadPage } from '../loadfail'
import ApexChart from '../components/ApexChart.vue'
import HomeWanHealth from './HomeWanHealth.vue'
import Badge from '../components/Badge.vue'
import Note from '../components/Note.vue'
import CopyButton from '../components/CopyButton.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import NetTopo from '../components/NetTopo.vue'
import NicPort from '../components/NicPort.vue'
import NicStrip from '../components/NicStrip.vue'
import Seg from '../components/Seg.vue'
import StatCard from '../components/StatCard.vue'
import StatusDot from '../components/StatusDot.vue'
import TweenText from '../components/TweenText.vue'
import { del, get, put } from '../api'
import { hasRole, isIPTVServer, session } from '../session'
import { INTERVAL, live, netLevel } from '../live'
import { bytes, duration, rate } from '../format'
import { locale, t, te, tm } from '../i18n'
import { alertDesc, alertIcon, alertTone, alertType, ifaceText, shortTime } from '../alertfmt'
import { alertSeq } from '../alerts'
import { usePoll, useSubscribe } from '../poll'
import { toast, toastError } from '../toast'

const POINTS = 60 // 每 5 秒一个点，共 5 分钟
const info = ref({})
const lic = ref({})
const history = reactive({ rx: [], tx: [] })
const stamp = ref(0)
const range = ref('live')
const hasMod = (n) => (session.modules || []).some((m) => m.name === n)
const hasRouter = computed(() => hasMod('router'))
// 负载历史、线路监控、终端列表、告警只有管理员和工程师能看；前台只显示实时数据
const canHist = computed(() => hasRole('admin', 'engineer'))

const st = computed(() => live.status || {})
// 数字：中文 1 万以上写成“3.2 万”，英文用千分位
const zh = () => locale() === 'zh-CN'
const wan10k = (n) => +(n / 10000).toFixed(n >= 100000 ? 0 : 1)
const fmtNum = (n) => (n == null ? '-' : !zh() ? n.toLocaleString('en') : n >= 10000 ? `${wan10k(n)} 万` : String(n))
const numVal = (n) => (n == null ? '-' : zh() && n >= 10000 ? String(wan10k(n)) : fmtNum(n))
const numUnit = (n) => (zh() && n >= 10000 ? '万' : '')
const joinMeta = (...a) => a.filter(Boolean).join(' · ') || ' '
const connPct = computed(() => (st.value.conns_max ? Math.round(st.value.conns / st.value.conns_max * 100) : 0))
const connLevel = computed(() => (connPct.value >= 95 ? 'danger' : connPct.value >= 80 ? 'warning' : ''))
const memPct = computed(() => (st.value.mem_total ? Math.round(st.value.mem_used / st.value.mem_total * 100) : 0))
const loadPct = computed(() => (st.value.load && st.value.cpu_cores ? Math.round(st.value.load[0] / st.value.cpu_cores * 100) : 0))
const hot = (v) => (v >= 95 ? 'danger' : v >= 80 ? 'warning' : '')
const rateNum = (v) => rate(v).split(' ')[0]
const rateUnit = (v) => rate(v).split(' ')[1]
function ifaceLabel(name) {
  const m = /^(wan|lan)(?:_(\d+))?(6?)$/.exec(name || '')
  return m ? `${m[1].toUpperCase()}${m[2] || 1}` : (name || t('dashboard.unassigned'))
}
// 运行时长（拓扑网关节点）：满 1 天按天，否则按小时
const upShort = (s) => (s >= 86400 ? t('home.days', { n: Math.floor(s / 86400) }) : t('home.hours', { n: Math.floor(s / 3600) }))

// 系统信息卡：硬件摘要（/system/info 的 hw）+ 系统运行时长（实时状态）；没有的项不显示
// CPU 型号去掉 (R)、(TM)、CPU、主频等字样（完整型号在悬停提示里）；OpenWrt 版本去掉修订号；硬盘按十进制 GB / TB
const shortCPU = (s) => (s || '').replace(/\((R|TM|tm)\)/g, '').replace(/\s*@.*$/, '').replace(/\b(CPU|Processor)\b/g, '').replace(/\s+/g, ' ').trim()
const diskSize = (n) => (n >= 1e12 ? `${+(n / 1e12).toFixed(1)} TB` : `${Math.round(n / 1e9)} GB`)
const sysItems = computed(() => {
  const h = info.value.hw || {}
  const cores = h.cpu_cores || st.value.cpu_cores
  const cpu = [shortCPU(h.cpu), cores ? t('dashboard.si_cores', { n: cores }) : ''].filter(Boolean).join(' · ')
  const mem = h.mem_total || st.value.mem_total
  const disk = h.disk_size ? [h.disk_model, diskSize(h.disk_size)].filter(Boolean).join(' · ') : ''
  return [
    { k: 'board', label: t('dashboard.si_board'), value: h.board },
    { k: 'cpu', label: 'CPU', value: cpu, tip: h.cpu ? `${h.cpu}${cores ? ' · ' + t('dashboard.si_cores', { n: cores }) : ''}` : '' },
    { k: 'mem', label: t('dashboard.si_mem'), value: mem ? bytes(mem) : '', cls: 'num' },
    { k: 'disk', label: t('dashboard.si_disk'), value: disk },
    { k: 'os', label: t('dashboard.si_os'), value: (h.release || '').replace(/\s+r\d+[-\w]*$/, ''), tip: h.release },
    { k: 'kernel', label: t('dashboard.si_kernel'), value: h.kernel, cls: 'num' },
    { k: 'ver', label: t('dashboard.base_version'), value: info.value.version, cls: 'num' },
    { k: 'up', label: t('dashboard.si_uptime'), value: st.value.uptime ? duration(st.value.uptime) : '' },
  ].filter((x) => x.value)
})

// 标题区：场所名（云平台备注名 → 授权给 → 主机名）、更新时间
const siteName = computed(() => (lic.value.bound && lic.value.device_name) || lic.value.hotel || info.value.hostname || t('app.name'))
const nowMs = ref(Date.now())
const updatedText = computed(() => {
  if (!live.updated) return t('home.loading')
  const s = Math.max(0, Math.round((nowMs.value - live.updated) / 1000))
  return s < 10 ? t('home.just_now') : t('home.ago', { n: s })
})

// ---------- 实时吞吐：每次采集记录外网合计速率 ----------
watch(() => live.tick, () => {
  if (!live.rated) return // 第一次采集、从隐藏回来后的第一次还算不出速率
  history.rx.push(live.wan.rx); history.tx.push(live.wan.tx)
  stamp.value = Date.now()
  if (history.rx.length > POINTS) { history.rx.shift(); history.tx.shift() }
})

// ---------- 负载历史（/system/load）：峰值、1 小时前的终端数、今日 / 近 7 天曲线 ----------
const hist24 = ref(null)
const hist7 = ref(null)
async function loadHist(r) {
  if (!canHist.value) return
  try {
    const v = await get('/system/load?range=' + r)
    if (r === '24h') hist24.value = v; else hist7.value = v
  } catch { /* 取不到时不显示峰值 */ }
}
const midnight = () => { const d = new Date(); d.setHours(0, 0, 0, 0); return d.getTime() / 1000 }
// 当前范围的历史：实时、今日取今天零点以后，近 7 天取全部
const curHist = computed(() => {
  const h = range.value === '7d' ? hist7.value?.history : hist24.value?.history
  if (!h?.ts?.length) return null
  const from = range.value === '7d' ? 0 : midnight()
  const i0 = h.ts.findIndex((x) => x >= from)
  if (i0 < 0) return null
  const cut = (a) => (a || []).slice(i0)
  return { ts: cut(h.ts), cpu: cut(h.cpu), mem: cut(h.mem), conns: cut(h.conns), rx: cut(h.rx), tx: cut(h.tx) }
})
const p2 = (n) => String(n).padStart(2, '0')
function when(ts) {
  const d = new Date(ts * 1000)
  const hm = `${p2(d.getHours())}:${p2(d.getMinutes())}`
  return range.value === '7d' ? `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${hm}` : hm
}
function maxOf(key) {
  const h = curHist.value
  const a = h?.[key]
  if (!a?.length) return null
  let i = 0
  for (let j = 1; j < a.length; j++) if (a[j] > a[i]) i = j
  return { v: a[i], t: when(h.ts[i]) }
}
const peak = computed(() => ({ conns: maxOf('conns'), cpu: maxOf('cpu'), mem: maxOf('mem'), rx: maxOf('rx'), tx: maxOf('tx') }))
// 在线终端：路由系统状态总览的实时值（与顶栏同一个请求），没有时用负载监控的当前值；和 1 小时前比
const terminals = computed(() => live.summary?.clients_online ?? hist24.value?.now?.terminals ?? null)
const termDiff = computed(() => {
  const h = hist24.value?.history
  if (!h?.ts?.length || terminals.value == null) return null
  const target = Date.now() / 1000 - 3600
  const i = h.ts.findIndex((x) => x >= target)
  if (i < 0 || h.ts[i] - target > 600 || h.terminals?.[i] == null) return null
  return terminals.value - h.terminals[i]
})
// 曲线：实时为最近 5 分钟（每 5 秒一点，横轴固定为这个时间窗）；今日 / 近 7 天为负载监控的历史。图例在卡片标题右侧，图里不再画
const chartSeries = computed(() => {
  const name = [t('dashboard.down'), t('dashboard.up')]
  if (range.value === 'live') {
    const end = stamp.value || Date.now()
    const pts = (arr) => arr.map((v, i) => [end - (arr.length - 1 - i) * INTERVAL, v])
    return [{ name: name[0], data: pts(history.rx) }, { name: name[1], data: pts(history.tx) }]
  }
  const h = curHist.value
  if (!h) return [{ name: name[0], data: [] }, { name: name[1], data: [] }]
  const pts = (a) => h.ts.map((x, i) => [x * 1000, a[i] || 0])
  return [{ name: name[0], data: pts(h.rx) }, { name: name[1], data: pts(h.tx) }]
})
const chartOptions = computed(() => {
  const end = stamp.value || Date.now()
  return {
    colors: ['var(--s-down)', 'var(--s-up)'],
    legend: { show: false },
    xaxis: range.value === 'live' ? { type: 'datetime', min: end - (POINTS - 1) * INTERVAL, max: end, labels: { datetimeUTC: false } } : { type: 'datetime', labels: { datetimeUTC: false } },
    yaxis: { min: 0, forceNiceScale: true, tickAmount: 4, labels: { formatter: (v) => (v ? rate(v) : '0') } },
    tooltip: { x: { format: range.value === '7d' ? 'MM-dd HH:mm' : 'HH:mm:ss' }, y: { formatter: (v) => rate(v) } },
  }
})

// ---------- 路由系统：线路（质量、今日流量）、网口承载的内网 / VLAN、终端；IPTV 运行状态 ----------
// 都走共享订阅（poll.js）：网口视图与首页网口卡片（HomePorts）共用一个请求；页面隐藏时暂停。
// 各内网的在线终端数取状态总览的 clients_by_iface（顶栏每 5 秒的合并请求里已经有），不再拉终端列表
const routerUrl = (path, need = true) => () => (hasRouter.value && need ? path : '')
const pvSub = useSubscribe(routerUrl('/m/router/monitor/ports'), 10000)
const portViews = computed(() => pvSub.data.value || [])
const linesSub = useSubscribe(() => (hasRouter.value && canHist.value ? '/m/router/monitor/lines' : ''), 10000)
const lines = computed(() => linesSub.data.value || [])
const iptvSub = useSubscribe(() => (hasMod('iptv') ? '/m/iptv/status' : ''), 10000)
const iptv = computed(() => (iptvSub.error.value ? null : iptvSub.data.value || null))
// 线路质量：未连上 bad；延迟 > 100 ms 或今日丢包 > 1% 为质量下降 warn；停用 off
const lossOf = (l) => { const d = l.today || {}; const p = (d.RXP || 0) + (d.TXP || 0); return p ? ((d.RXD || 0) + (d.TXD || 0)) / p * 100 : 0 }
function lineLevel(l) {
  if (l.disabled) return 'off'
  if (!l.detect?.online) return 'bad'
  return (l.detect.latency || 0) > 100 || lossOf(l) > 1 ? 'warn' : 'ok'
}
const lineName = (l) => l.label || ifaceText(l.name)
const wanCard = computed(() => {
  const s = live.summary
  if (!s || !s.wan_total) {
    // 没装路由系统或没有外网：按 WAN 口是否插线
    const w = live.ports.filter((p) => p.role === 'wan')
    const up = w.filter((p) => p.link).length
    if (!w.length) return { value: '-', unit: '', dot: 'off', tag: t('home.no_wan'), tagKind: '' }
    return { value: String(up), unit: t('home.of_online', { n: w.length }), dot: up === w.length ? 'ok' : up ? 'warn' : 'fault', tag: '', tagKind: '' }
  }
  const lv = netLevel.value
  const bad = lines.value.filter((l) => lineLevel(l) === 'bad')
  const warn = lines.value.filter((l) => lineLevel(l) === 'warn')
  let tag = '', tagKind = ''
  if (bad.length) { tag = t('home.line_down', { n: bad.map(lineName).join('、') }); tagKind = 'bad' }
  else if (warn.length) { tag = t('home.line_degraded', { n: warn.map(lineName).join('、') }); tagKind = 'warn' }
  else if (lv === 'ok') { tag = t('home.lines_ok'); tagKind = 'ok' }
  else { tag = t('home.lines_part', { n: s.wan_total - s.wan_online }); tagKind = 'bad' }
  const dot = lv === 'ok' ? (warn.length ? 'warn' : 'ok') : lv === 'warn' ? 'warn' : 'fault'
  return { value: String(s.wan_online), unit: t('home.of_online', { n: s.wan_total }), dot, tag, tagKind }
})
// IPTV 服务器模式（决定 2026-12-09）：不当路由器，首页不显示终端数、协议流量、终端体验
const iptvServer = computed(() => isIPTVServer())
// DHCP 剩余地址（路由系统的状态总览）：少于 10% 为留意，没有剩余为故障
const dhcp = computed(() => {
  const s = live.summary
  if (!hasRouter.value || !s?.dhcp_total) return null
  const used = s.dhcp_total - s.dhcp_free
  return { free: s.dhcp_free, total: s.dhcp_total, pct: Math.round(used / s.dhcp_total * 100),
    variant: s.dhcp_free === 0 ? 'danger' : s.dhcp_free / s.dhcp_total < 0.1 ? 'warning' : '' }
})
// 长时间掉线的线路：名称、掉线多久、原因（原因的文字在路由系统模块的词条里，没载入时不写原因）
const nowSec = computed(() => Math.floor(nowMs.value / 1000))
const lineAlarms = computed(() => (hasRouter.value ? live.summary?.alarms || [] : []).map((a) => {
  const rk = 'm.router.net.reason_' + (a.reason || 'http')
  const reason = te(rk) ? t(rk) : ''
  const d = duration(Math.max(0, nowSec.value - (a.since || nowSec.value)))
  return { name: a.name, text: reason ? t('home.line_alarm_r', { name: a.label || a.name, d, reason }) : t('home.line_alarm', { name: a.label || a.name, d }) }
}))
const todayBytes = computed(() => (lines.value.length ? lines.value.reduce((s, l) => s + (l.today?.RX || 0) + (l.today?.TX || 0), 0) : null))

// ---------- 网络拓扑（只画有数据的部分，不画假设备） ----------
const maskBits = (m) => (m || '').split('.').reduce((s, x) => s + ((+x >>> 0).toString(2).match(/1/g) || []).length, 0)
const topo = computed(() => {
  const nodes = [], edges = []
  const columns = [{ key: 'wan', title: t('home.col_wan') }, { key: 'gw', title: t('home.col_gw') }, { key: 'lan', title: t('home.col_lan') }, { key: 'term', title: t('home.col_term') }]
  // 外网线路（线路监控）；没有线路监控数据时（如前台角色）按网口承载的外网画
  for (const l of lines.value) {
    const lv = lineLevel(l)
    const sub = lv === 'off' ? t('home.line_disabled') : !l.detect?.online ? t('home.line_offline') : t('home.lat_loss', { lat: l.detect.latency ?? '-', loss: lossOf(l).toFixed(1) })
    nodes.push({ id: 'l-' + l.name, col: 0, title: lineName(l), sub, icon: 'world', level: lv, to: '/m/router/monitor' })
    const label = lv === 'ok' || lv === 'warn' ? t('home.edge_down', { v: rate(l.rx_rate || 0) }) + (lv === 'warn' ? ' · ' + t('home.edge_loss', { v: lossOf(l).toFixed(1) }) : '') : ''
    edges.push({ from: 'l-' + l.name, to: 'gw', level: lv, label })
  }
  if (!lines.value.length) {
    for (const p of portViews.value.filter((x) => x.kind === 'wan')) {
      for (const it of p.items || []) {
        const lv = it.fault ? 'bad' : it.up ? 'ok' : 'off'
        nodes.push({ id: 'l-' + it.name, col: 0, title: it.label || it.name, sub: it.addr || '', icon: 'world', level: lv, to: '/m/router/monitor' })
        edges.push({ from: 'l-' + it.name, to: 'gw', level: lv })
      }
    }
  }
  // IPTV 组播上联（装了 IPTV 且配置了上联时）
  const tv = iptv.value
  if (tv && tv.uplinks) {
    const ports = portViews.value.filter((p) => p.kind === 'claimed' && /iptv/i.test(p.claimed_by || '')).map((p) => p.name)
    const lv = tv.abnormal ? 'warn' : tv.running ? 'ok' : 'off'
    const iptvMod = session.modules.find((m) => m.name === 'iptv')
    nodes.push({ id: 'iptv', col: 0, title: t('home.iptv_up'), sub: [ports.join(' / '), t('home.iptv_ch', { a: tv.running || 0, b: tv.enabled ?? tv.total ?? 0 })].filter(Boolean).join(' · '),
      icon: 'device-tv', level: lv, to: iptvMod?.menu?.[0]?.path || null })
    edges.push({ from: 'iptv', to: 'gw', level: lv, label: tv.viewers ? t('home.iptv_viewers', { n: tv.viewers }) : '' })
  }
  // 网关
  const s = st.value
  const lanAddr = portViews.value.flatMap((p) => p.items || []).find((it) => it.kind === 'lan')?.addr || ''
  nodes.push({
    id: 'gw', col: 1, kind: 'big', icon: 'router', title: info.value.hostname || t('app.name'), sub: lanAddr, level: netLevel.value || 'ok', to: '/system/load',
    extra: [
      t('home.gw_l1', { c: s.cpu_percent ?? '-', m: memPct.value }),
      t('home.gw_l2', { n: s.conns != null ? s.conns.toLocaleString('en') : '-', u: s.uptime ? upShort(s.uptime) : '-' }),
    ],
  })
  // 内网 / VLAN（同一内网的多个网口只画一次）→ 在线终端数
  const seen = new Set()
  const counts = live.summary?.clients_by_iface || null
  for (const p of portViews.value.filter((x) => x.kind === 'lan')) {
    for (const it of p.items || []) {
      if (seen.has(it.name)) continue
      seen.add(it.name)
      const n = counts ? counts[it.name] || 0 : it.kind === 'lan' ? p.clients : null
      const lv = it.fault ? 'bad' : it.up || p.link ? 'ok' : 'off'
      const id = 'n-' + it.name
      nodes.push({ id, col: 2, title: it.label || it.name, sub: it.addr ? `${it.addr}/${maskBits(it.mask)}` : '', icon: it.kind === 'vlan' ? 'layers' : 'network', level: lv,
        to: it.kind === 'vlan' ? '/m/router/vlan' : { path: '/m/router/wan', query: { port: p.name } } })
      edges.push({ from: 'gw', to: id, level: lv })
      if (n != null) {
        nodes.push({ id: 't-' + it.name, col: 3, kind: 'pill', icon: 'devices', title: String(n), to: '/m/router/clients' })
        edges.push({ from: id, to: 't-' + it.name, level: n ? '' : 'off' })
      }
    }
  }
  return { columns, nodes, edges }
})

// ---------- 告警动态（最近 5 条） ----------
const alerts = ref([])
const alertsLoaded = ref(false)
async function loadAlerts() {
  if (!canHist.value) return
  try { alerts.value = (await get('/logs/alert?limit=5&offset=0')).items || [] } catch { /* 保持原值 */ }
  alertsLoaded.value = true
}

// ---------- 定时刷新（统一轮询，页面隐藏时暂停）：负载历史 1 分钟、近 7 天 5 分钟；
// 告警动态跟着顶栏未读数（alerts.js 每 30 秒）变化再取，另外每 5 分钟兜底取一次 ----------
onMounted(() => {
  get('/system/info').then((v) => { info.value = v }).catch(() => {})
  get('/system/license').then((v) => { lic.value = v }).catch(() => {})
})
usePoll(() => loadHist('24h'), 60000)
usePoll(() => (range.value === '7d' ? loadHist('7d') : null), 300000, { immediate: false })
usePoll(loadAlerts, 300000)
watch(alertSeq, loadAlerts)
usePoll(() => { nowMs.value = Date.now() }, 5000, { immediate: false })
watch(range, (r) => { if (r === '7d' && !hist7.value) loadHist('7d') })

// 已安装模块的首页卡片
const widgets = shallowRef([])
const traffic = shallowRef(null) // 第一个提供 widgets.traffic 的模块
const portsWidget = shallowRef(null) // 第一个提供 widgets.ports 的模块
// 模块提供的独立卡片（widgets.cards：[{ id, title（模块词条）, comp, w, after, staff }]，如路由系统的“终端体验”）
const modCards = shallowRef([])
const modFailed = ref(false) // 有模块的页面包下载失败
watch(() => session.modules, async (mods) => {
  let failed = false
  const out = []
  const cards = []
  let tr = null
  for (const m of mods || []) {
    if (!m.web) continue
    const def = await loadModule(m.name, m)
    if (def?.failed) failed = true
    if (def?.widgets?.home) out.push({ name: m.name, title: tm(m, m.title), comp: markRaw(def.widgets.home) })
    if (def?.widgets?.traffic && !tr) tr = markRaw(def.widgets.traffic)
    if (def?.widgets?.ports && !portsWidget.value) portsWidget.value = markRaw(def.widgets.ports)
    for (const c of def?.widgets?.cards || []) if (c?.id && c.comp) cards.push({ ...c, name: m.name, comp: markRaw(c.comp) })
  }
  widgets.value = out
  modCards.value = cards
  modFailed.value = failed
  traffic.value = tr
}, { immediate: true })

// ---------- 编辑布局 ----------
// 卡片：w 为 0 时占满一行；w > 0 为半宽卡片，相邻的两个半宽卡片排成一行，宽度按 w 的比例（单独一个时占满一行）。
// 不可用的卡片（没装的模块、当前角色看不到的）不出现。这里的顺序就是默认布局（需求《部分修改2》的图）：
// 关键指标；接口状态（宽）+ 系统信息；网络拓扑；外网健康 + 终端体验；实时吞吐（宽）+ 告警动态；协议流量；其余默认隐藏
const blocks = computed(() => {
  const list = [{ id: 'kpi', title: t('home.blk_kpi'), w: 0 }]
  list.push({ id: 'ports', title: t('dashboard.ports_state'), w: 3 })
  list.push({ id: 'sys', title: t('dashboard.sysinfo'), w: 2 })
  if (hasRouter.value) list.push({ id: 'topo', title: t('home.topo'), w: 0 })
  if (hasRouter.value && canHist.value) list.push({ id: 'wanhealth', title: t('home.wan_health'), w: 0 })
  list.push({ id: 'throughput', title: t('home.throughput'), w: 2 })
  if (canHist.value) list.push({ id: 'alerts', title: t('home.alerts'), w: 1 })
  if (traffic.value && !iptvServer.value) list.push({ id: 'traffic', title: t('home.blk_traffic'), w: 0 })
  list.push({ id: 'metrics', title: t('home.blk_metrics'), w: 0 })
  for (const w of widgets.value) list.push({ id: 'mod.' + w.name, title: t('home.blk_mod', { m: w.title }), w: 0, comp: w.comp })
  // 模块的独立卡片（id 为 card.<模块>.<卡片>，默认显示）：放在 after 指定的卡片后面；那张卡片占满一行时改成与它并排
  for (const c of modCards.value) {
    if (c.staff && !canHist.value) continue
    if (iptvServer.value && `${c.name}.${c.id}` === 'router.experience') continue // 终端体验：IPTV 服务器没有终端
    const b = { id: `card.${c.name}.${c.id}`, title: t(`m.${c.name}.${c.title}`), w: c.w || 0, comp: c.comp }
    const i = list.findIndex((x) => x.id === c.after)
    if (i < 0) { list.splice(list.findIndex((x) => x.id === 'metrics'), 0, b); continue }
    if (b.w && !list[i].w) list[i] = { ...list[i], w: b.w }
    list.splice(i + 1, 0, b)
  }
  return list
})
// 默认隐藏的卡片：系统指标、模块首页卡片（内容与关键指标重复）
const defaultHidden = () => blocks.value.filter((b) => b.id === 'metrics' || b.id.startsWith('mod.')).map((b) => b.id)
const PREF_KEY = 'home.layout'
const saved = ref(null) // 保存过的布局 {v, order, hidden}；没有保存过为 null
const layoutReady = ref(false)
const edit = ref(false)
const saving = ref(false)
const draft = reactive({ order: [], hidden: [] })

const strList = (a) => (Array.isArray(a) ? [...new Set(a.filter((x) => typeof x === 'string'))] : [])
// 按保存的布局排列当前可用的卡片：保存时没有的卡片（如后来安装的模块）插在默认顺序里它前一个卡片的后面
function arrange(pref) {
  const ids = blocks.value.map((b) => b.id)
  const order = strList(pref?.order).filter((id) => ids.includes(id))
  ids.forEach((id, i) => {
    if (order.includes(id)) return
    let at = 0
    for (let j = i - 1; j >= 0; j--) {
      const k = order.indexOf(ids[j])
      if (k >= 0) { at = k + 1; break }
    }
    order.splice(at, 0, id)
  })
  // 没有保存过布局：用默认隐藏；保存过的布局里没有出现过的卡片（后来安装的模块）也按默认决定是否隐藏
  const seen = new Set([...strList(pref?.order), ...strList(pref?.hidden)])
  const hidden = pref ? strList(pref.hidden) : []
  for (const id of defaultHidden()) if (!seen.has(id) && !hidden.includes(id)) hidden.push(id)
  return { order, hidden: hidden.filter((id) => ids.includes(id)) }
}
const current = computed(() => (edit.value ? arrange(draft) : arrange(saved.value)))
const byId = computed(() => Object.fromEntries(blocks.value.map((b) => [b.id, b])))
// 显示的卡片（按顺序），first / last 供上移、下移按钮判断
const shown = computed(() => {
  const list = current.value.order.filter((id) => !current.value.hidden.includes(id)).map((id) => ({ ...byId.value[id] }))
  list.forEach((b, i) => { b.first = i === 0; b.last = i === list.length - 1 })
  return list
})
const hiddenBlocks = computed(() => current.value.order.filter((id) => current.value.hidden.includes(id)).map((id) => byId.value[id]))
const rows = computed(() => {
  const out = []
  const list = shown.value
  for (let i = 0; i < list.length; i++) {
    if (list[i].w && list[i + 1]?.w) { out.push([list[i], list[i + 1]]); i++ } else out.push([list[i]])
  }
  return out
})

async function loadLayout() {
  try {
    const v = (await get('/ui/prefs')).prefs?.[PREF_KEY]
    saved.value = v && typeof v === 'object' ? v : null
  } catch { /* 取不到时用默认布局 */ }
  layoutReady.value = true
}

function startEdit() {
  const a = arrange(saved.value)
  draft.order = a.order
  draft.hidden = a.hidden
  edit.value = true
}
function cancelEdit() { edit.value = false; resetDrag() }
function resetDraft() {
  draft.order = blocks.value.map((b) => b.id)
  draft.hidden = defaultHidden()
}
async function saveLayout() {
  const a = arrange(draft)
  const known = new Set(blocks.value.map((b) => b.id))
  // 现在没有的卡片（模块暂时卸载等）保留原来的记录，装回来后回到原位置
  const keepOrder = strList(saved.value?.order).filter((id) => !known.has(id))
  const keepHidden = strList(saved.value?.hidden).filter((id) => !known.has(id))
  const isDefault = a.hidden.join() === defaultHidden().join() && !keepOrder.length && !keepHidden.length && a.order.join() === blocks.value.map((b) => b.id).join()
  const value = { v: 1, order: [...a.order, ...keepOrder], hidden: [...a.hidden, ...keepHidden] }
  saving.value = true
  try {
    if (isDefault) await del('/ui/prefs/' + PREF_KEY)
    else await put('/ui/prefs/' + PREF_KEY, { value })
    saved.value = isDefault ? null : value
    edit.value = false
    toast(isDefault ? t('home.layout_reset') : t('home.layout_saved'))
  } catch (e) { toastError(e) } finally { saving.value = false }
}

// 上移 / 下移：和相邻的显示中的卡片交换位置（手机上代替拖动，也方便键盘操作）
function move(b, d) {
  const vis = shown.value.map((x) => x.id)
  const i = vis.indexOf(b.id)
  const other = vis[i + d]
  if (i < 0 || !other) return
  const o = arrange(draft).order
  const x = o.indexOf(b.id), y = o.indexOf(other)
  ;[o[x], o[y]] = [o[y], o[x]]
  draft.order = o
  nextTick(() => document.querySelector(`[data-blk="${b.id}"]`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}
function hideBlk(b) { draft.hidden = [...draft.hidden.filter((x) => x !== b.id), b.id] }
function showBlk(b) { draft.hidden = draft.hidden.filter((x) => x !== b.id) }

// 拖动排序（宽屏、鼠标）：拖到另一个卡片的前半部分放在它前面，后半部分放在它后面；并排的卡片按左右判断
const canDrag = ref(false)
const fineMQ = window.matchMedia('(pointer: fine) and (min-width: 761px)')
const syncDrag = () => { canDrag.value = fineMQ.matches }
syncDrag()
fineMQ.addEventListener('change', syncDrag)
onBeforeUnmount(() => fineMQ.removeEventListener('change', syncDrag))
const drag = reactive({ id: '', over: '', pos: '', side: false })
function onDragStart(e, b) {
  if (!canDrag.value) { e.preventDefault(); return }
  drag.id = b.id
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData('text/plain', b.id)
}
function onDragOver(e, b, side) {
  if (!drag.id || drag.id === b.id) return
  e.preventDefault()
  e.dataTransfer.dropEffect = 'move'
  const r = e.currentTarget.getBoundingClientRect()
  const before = side ? e.clientX < r.left + r.width / 2 : e.clientY < r.top + r.height / 2
  Object.assign(drag, { over: b.id, pos: before ? 'before' : 'after', side })
}
function onDragLeave(b) { if (drag.over === b.id) drag.over = '' }
function onDrop(e) {
  e.preventDefault()
  if (drag.id && drag.over && drag.id !== drag.over) {
    const o = arrange(draft).order.filter((x) => x !== drag.id)
    o.splice(o.indexOf(drag.over) + (drag.pos === 'after' ? 1 : 0), 0, drag.id)
    draft.order = o
  }
  resetDrag()
}
function resetDrag() { Object.assign(drag, { id: '', over: '', pos: '', side: false }) }
function dropCls(b) {
  const c = ['db-edit']
  if (drag.id === b.id) c.push('dragging')
  if (drag.over === b.id) c.push('drop-' + (drag.side ? (drag.pos === 'before' ? 'l' : 'r') : (drag.pos === 'before' ? 't' : 'b')))
  return c
}

onMounted(loadLayout)
</script>

<style scoped>
.db-hd p { overflow-wrap: anywhere; }
/* 卡片列表：每行一个卡片，或两个半宽卡片并排（一样高） */
.db-blocks { display: flex; flex-direction: column; gap: var(--sp-4); }
.db-pair { display: grid; gap: var(--sp-4); align-items: stretch; }
.db-blk { position: relative; display: flex; flex-direction: column; min-width: 0; }
.db-blk-c { flex: 1; display: flex; flex-direction: column; min-width: 0; }
.db-blk-c > :deep(*) { margin-top: 0; }
.db-blk-c > .card { flex: 1; }
.db-blk-c > :deep(.card + .card), .db-blk-c > :deep(.stats + .note), .db-blk-c > :deep(.note + .stats) { margin-top: var(--sp-4); }
/* 并排卡片（需求《部分修改2》）：同一行的两张卡片一样高——行高取两张里较高的那张，但不超过 --db-pair-max；
   内容超出时在卡片内容区里滚动，不撑高这一行；只剩空状态的卡片把空状态放在中间。
   对所有并排的卡片都生效（基座卡片、模块提供的卡片、编辑布局后新组成的并排），窄屏改成一列后按内容自然高度 */
@media (min-width: 1101px) {
  .db-pair { --db-pair-max: 440px; }
  .db-pair .db-blk-c > :deep(.card) { display: flex; flex-direction: column; min-height: 0; max-height: var(--db-pair-max); }
  .db-pair .db-blk-c > :deep(.card > .card-h) { flex: none; }
  .db-pair .db-blk-c > :deep(.card > :is(.card-b, .fold-b)) { flex: 1 1 auto; min-height: 0; overflow-y: auto; scrollbar-width: thin; }
  .db-pair .db-blk-c > :deep(.card > .fold-b) { display: flex; flex-direction: column; }
  .db-pair .db-blk-c > :deep(.card > .fold-b > .card-b) { flex: 1 0 auto; }
  .db-pair .db-blk-c > :deep(.card .card-b:has(> .empty:only-child)) { display: grid; place-items: center; }
}
/* 编辑模式：虚线框 + 上方工具条；卡片内容不能点击 */
.db-ed-btn { white-space: nowrap; }
.db-ed-hint { display: inline-flex; align-items: center; gap: 6px; color: var(--accent); }
.db-blk.db-edit { padding: 0 8px 8px; border: 1px dashed color-mix(in srgb, var(--accent) 55%, var(--border)); border-radius: var(--r-lg, 10px); background: color-mix(in srgb, var(--accent) 4%, transparent); }
.db-blk.db-edit[draggable="true"] { cursor: grab; }
.db-blk.db-edit .db-blk-c { pointer-events: none; user-select: none; opacity: .8; }
.db-blk.dragging { opacity: .45; }
.db-ed-bar { display: flex; align-items: center; gap: 4px; min-height: 36px; padding: 2px 0 2px 2px; font-size: var(--fs-13); }
.db-ed-bar > b { font-weight: 600; min-width: 0; }
.db-grip { color: var(--text-3); margin-right: 2px; }
.db-blk.drop-t::before, .db-blk.drop-b::before, .db-blk.drop-l::before, .db-blk.drop-r::before { content: ""; position: absolute; z-index: 2; background: var(--accent); border-radius: 2px; }
.db-blk.drop-t::before { left: 0; right: 0; top: -9px; height: 3px; }
.db-blk.drop-b::before { left: 0; right: 0; bottom: -9px; height: 3px; }
.db-blk.drop-l::before { top: 0; bottom: 0; left: -9px; width: 3px; }
.db-blk.drop-r::before { top: 0; bottom: 0; right: -9px; width: 3px; }
.db-tray-l { display: flex; flex-wrap: wrap; gap: 8px; }
.db-alarms { display: flex; flex-direction: column; gap: 8px; margin-bottom: var(--sp-4); }
/* 装了路由系统时关键指标多一块 DHCP 剩余地址：宽屏 6 列，中等宽度 3 列两行 */
.stats.rich.db-kpi6 { grid-template-columns: repeat(6, minmax(0, 1fr)); }
@media (max-width: 1180px) { .stats.rich.db-kpi6 { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 760px) { .stats.rich.db-kpi6 { grid-template-columns: 1fr 1fr; } }
/* 系统信息：两列键值（每格“名称 | 值”，值放不下时省略，悬停看全文），机器码、已装模块占整行；
   行高 20px、行距 4px，与原来一列 5 行的高度基本一样；卡片窄于 440px（手机）时一列 */
.db-si-w { container-type: inline-size; }
.db-si { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px 16px; margin: 0; font-size: var(--fs-13); }
.db-si > div { display: grid; grid-template-columns: 56px minmax(0, 1fr); align-items: center; gap: 8px; min-width: 0; min-height: 20px; }
.db-si > .w2 { grid-column: 1 / -1; }
.db-si dt { color: var(--text-3); font-size: var(--fs-12); white-space: nowrap; }
.db-si dd { margin: 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; line-height: 20px; }
@container (max-width: 440px) { .db-si { grid-template-columns: minmax(0, 1fr); } }
/* 机器码和复制按钮在一行里居中对齐，不撑高这一行 */
.db-si dd.db-mc { display: flex; align-items: center; gap: 2px; overflow: visible; }
.db-mc .mono { overflow-wrap: anywhere; white-space: normal; }
.db-mc :deep(.zq-copy) { flex: none; width: 24px; height: 24px; margin: -2px 0; }
.db-si dd.db-mods { display: flex; flex-wrap: wrap; gap: 4px; white-space: normal; overflow: visible; }
.db-legend { gap: 14px; font-size: var(--fs-12); color: var(--text-2); }
.db-legend > span { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.db-legend i { width: 10px; height: 3px; border-radius: 2px; }
.db-legend i.dn { background: var(--s-down); }
.db-legend i.upl { background: var(--s-up); }
.db-live { display: flex; flex-wrap: wrap; gap: 8px 40px; margin-bottom: 4px; }
.db-live > div { display: flex; flex-direction: column; gap: 2px; }
.db-live > div > span { font-size: var(--fs-12); color: var(--text-3); } /* 只管标题；数字里的 TweenText 也是 span */
.db-live b { font-size: var(--fs-20); font-weight: 600; }
.db-more { font-size: var(--fs-12); white-space: nowrap; }
/* 告警动态：时间 | 图标 | 标题 + 说明，图标之间竖线连接 */
.db-tl { list-style: none; margin: 0; padding: 0; }
.db-tl li { position: relative; display: grid; grid-template-columns: 44px 26px minmax(0, 1fr); gap: 10px; padding-bottom: 18px; }
.db-tl li:last-child { padding-bottom: 0; }
.db-tl li:not(:last-child)::before { content: ""; position: absolute; left: 66px; top: 30px; bottom: 4px; width: 1px; background: var(--line); }
.db-tl-t { font-size: var(--fs-12); color: var(--text-3); line-height: 26px; white-space: nowrap; }
.db-tl-ic { width: 26px; height: 26px; display: grid; place-items: center; border-radius: 50%; background: var(--accent-soft); color: var(--accent); }
.db-tl-ic.ok { background: var(--ok-soft); color: var(--ok); }
.db-tl-ic.warn { background: var(--warn-soft); color: var(--warn); }
.db-tl-ic.bad { background: var(--danger-soft); color: var(--danger); }
.db-tl-tx { min-width: 0; display: flex; flex-direction: column; gap: 2px; padding-top: 3px; }
.db-tl-tx b { font-size: var(--fs-13); font-weight: 500; }
.db-tl-tx small { font-size: var(--fs-12); color: var(--text-3); }
@media (max-width: 1100px) {
  .db-pair { grid-template-columns: minmax(0, 1fr) !important; }
}
@media (max-width: 760px) {
  .db-legend .faint { display: none; }
  .db-live { gap: 8px 24px; }
}
</style>
