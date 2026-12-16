<template>
  <!-- 服务设置：标题区、授权条、页签（播放输出 / 组播输出 / 运行与资源 / 缩略图 / 频道列表地址），有改动时用保存栏提交 -->
  <PageHeader :title="mt('set.title')" :hint="mt('set.page_hint')" />
  <LicenseBar :lic="lic" />
  <Tabs v-model="tab" :items="tabs" flush />

  <ZqForm ref="form" class="set-form" @submit="save">
    <!-- 播放输出：端口和提供播放的内网 -->
    <Card v-show="tab === 'out'" :title="mt('set.card_out')" icon="tv-pulse" flush collapsible collapse-key="iptv.set.out">
      <div class="srows">
        <NumRow k="port" />
        <div class="srow">
          <div class="sl"><b>{{ mt('out.http_ifaces') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('out.http_hint') }}</span></div></div>
          <div class="ctl set-col"><TagInput v-model="f.http_ifaces" :options="ifaceOptions" :placeholder="mt('out.all_ifaces')" />
            <div class="help">{{ f.http_ifaces.length ? mt('out.http_some') : mt('out.http_empty') }}</div></div>
        </div>
        <!-- 自动发现：固定地址 198.19.255.254 由路由系统在内核里转到输出端口；关闭时撤销 -->
        <div class="srow">
          <div class="sl"><b>{{ mt('vip.title') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('vip.hint') }}</span></div></div>
          <div class="ctl"><Switch v-model="f.discover" :label="mt('vip.title')" />
            <span class="mono">http://{{ vip.addr || '198.19.255.254' }}/</span>
            <StatusDot :level="vipLevel">{{ mt('vip.state_' + (vip.state || 'pending'), { module: vip.module || '?' }) }}</StatusDot></div>
        </div>
        <div v-if="vip.domain" class="srow">
          <div class="sl"><b>{{ mt('vip.domain') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('vip.domain_hint') }}</span></div></div>
          <div class="ctl"><span class="mono">http://{{ vip.domain }}/</span></div>
        </div>
        <!-- IPTV 服务器模式：允许访问的网段 + 回程网关（代替旁路模式和“提供播放的内网”） -->
        <template v-if="srv">
          <div class="srow">
            <div class="sl"><label for="iptv-srv-nets"><b>{{ mt('srv.nets') }}</b></label>
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('srv.nets_hint', { port: f.port }) }}</span></div>
              <div v-if="srvErr" class="err-t">{{ srvErr }}</div></div>
            <div class="ctl set-col">
              <textarea id="iptv-srv-nets" v-model="allowText" class="inp mono" rows="4" spellcheck="false" :placeholder="'10.23.45.0/24\n192.168.50.0/24'" />
              <div class="help">{{ srvNote }}</div>
              <StatusDot :level="srvLevel">{{ srvState }}</StatusDot></div>
          </div>
          <div class="srow">
            <div class="sl"><label for="iptv-srv-gw"><b>{{ mt('srv.gw') }}</b></label>
              <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('srv.gw_hint') }}</span></div></div>
            <div class="ctl set-col"><IpInput id="iptv-srv-gw" v-model="f.return_gw" kind="ip" :placeholder="mt('srv.gw_ph')" />
              <div v-if="srvInfo.cross?.length" class="help" :class="{ 'warn-t': !f.return_gw }">{{ mt('srv.cross', { nets: srvInfo.cross.join('、') }) }}</div></div>
          </div>
        </template>
        <!-- 旁路模式：网关旁路接在酒店原有网络里、电视盒子在外网侧时打开；路由系统只对来源网段放行输出端口和发现端口 -->
        <div class="srow">
          <div class="sl"><b>{{ mt('bp.title') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('bp.hint') }}</span></div></div>
          <div class="ctl"><Switch v-model="f.bypass" :label="mt('bp.title')" @update:model-value="bypassToggled" />
            <StatusDot v-if="saved.bypass" :level="bpLevel">{{ mt('bp.state_' + (bp.state || 'pending'), { port: bp.port || saved.port }) }}</StatusDot></div>
        </div>
        <div v-if="f.bypass && !srv" class="srow dep">
          <div class="sl"><label for="iptv-bp-nets"><b>{{ mt('bp.nets') }}</b></label>
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('bp.nets_hint', { port: f.port }) }}</span></div>
            <div v-if="bpErr" class="err-t">{{ bpErr }}</div></div>
          <div class="ctl set-col">
            <textarea id="iptv-bp-nets" v-model="netsText" class="inp mono" rows="3" spellcheck="false" :placeholder="'10.10.10.0/24\n192.168.50.20'" />
            <div class="help">{{ mt('bp.nets_note') }}</div></div>
        </div>
      </div>
      <Note v-if="srv" kind="info">{{ mt('srv.note') }}</Note>
      <Note v-if="f.bypass && !srv" kind="warn">{{ mt('bp.warn', { port: f.port }) }}</Note>
      <Note v-if="ifacesLoaded && !ifaces.length" kind="warn">{{ mt('out.no_ifaces') }}</Note>
    </Card>
    <SplashCard v-if="tab === 'out'" />

    <!-- 组播输出：发组播的内网和地址 -->
    <Card v-show="tab === 'mc'" :title="mt('set.tab_mc')" :sub="mt('out.mc_sub')" icon="broadcast" flush collapsible collapse-key="iptv.set.mc">
      <div class="srows">
        <div class="srow">
          <div class="sl"><b>{{ mt('out.mc_ifaces_short') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('out.mc_hint') }}</span></div></div>
          <div class="ctl set-col"><TagInput v-model="f.mc_ifaces" :options="ifaceOptions" :placeholder="mt('out.mc_none')" />
            <div class="help" :class="{ 'warn-t': !f.mc_ifaces.length }">{{ f.mc_ifaces.length ? mt('out.mc_some') : mt('out.mc_empty') }}</div></div>
        </div>
        <div class="srow">
          <div class="sl"><b>{{ mt('out.mc_base') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('out.mc_addr_hint') }}</span></div></div>
          <div class="ctl"><IpInput v-model="f.mc_base" kind="ip" required /></div>
        </div>
        <NumRow k="mc_port" />
        <div class="srow">
          <div class="sl"><b>{{ mt('out.mc_proto') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('out.mc_proto_hint') }}</span></div></div>
          <div class="ctl"><Seg v-model="f.mc_proto" :options="[{ value: 'udp', label: 'UDP' }, { value: 'rtp', label: 'RTP' }]" size="sm" /></div>
        </div>
        <NumRow k="mc_ttl" />
      </div>
      <Note v-if="ifacesLoaded && !ifaces.length" kind="warn">{{ mt('out.no_ifaces') }}</Note>
    </Card>

    <!-- 运行与资源 -->
    <Card v-show="tab === 'run'" :title="mt('set.tab_run')" icon="cpu" flush collapsible collapse-key="iptv.set.run">
      <div class="srows">
        <NumRow v-for="k in ['idle_stop', 'hls_segments', 'hls_duration', 'timeout', 'mem_limit', 'max_remux', 'max_transcode']" :key="k" :k="k" />
      </div>
    </Card>
    <!-- 软件转码组件（安装、卸载马上生效，不走保存栏） -->
    <FFmpegCard v-show="tab === 'run'" />
    <LogoLibCard v-if="tab === 'logo'" />

    <!-- 缩略图 -->
    <Card v-show="tab === 'thumb'" :title="mt('set.tab_thumb')" icon="device-tv" flush collapsible collapse-key="iptv.set.thumb">
      <div class="srows">
        <div class="srow">
          <div class="sl"><b>{{ mt('set.thumb_auto') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('set.thumb_auto_hint') }}</span></div></div>
          <div class="ctl"><Switch v-model="f.thumb_auto" :label="mt('set.thumb_auto')" /></div>
        </div>
        <NumRow k="thumb_every" dep :dis="!f.thumb_auto" />
        <NumRow k="thumb_focus" dep :dis="!f.thumb_auto" />
      </div>
    </Card>


    <!-- 给播放器导入的频道列表 -->
    <Card v-show="tab === 'pl'" :title="mt('set.playlists')" :sub="mt('set.playlists_hint')" icon="list" flush collapsible collapse-key="iptv.set.pl">
      <PlaylistLinks :port="saved.port" :groups="groups" />
    </Card>
    <Note v-if="error" kind="bad">{{ error }}</Note>
  </ZqForm>

  <SaveBar :dirty="dirty" :busy="busy" @save="save" @reset="reset">
    <template v-if="riskText" #save>
      <ConfirmButton btn-class="btn pri" :danger="false" :disabled="busy" :message="riskText" :action="save">
        {{ t('common.save') }}
      </ConfirmButton>
    </template>
  </SaveBar>
</template>

<script setup>
import { computed, defineComponent, h, onMounted, reactive, ref, watch } from 'vue'
import { Card, ConfirmButton, Icon, IpInput, Note, PageHeader, SaveBar, Seg, StatusDot, Switch, Tabs, TagInput, ZqForm, errText, moduleApi, moduleT, t, toast, toastError, useDirty } from '@zq/sdk'
import LicenseBar from '../components/LicenseBar.vue'
import PlaylistLinks from '../components/PlaylistLinks.vue'
import FFmpegCard from '../components/FFmpegCard.vue'
import LogoLibCard from '../components/LogoLibCard.vue'
import SplashCard from '../components/SplashCard.vue'

const mt = moduleT('iptv')
const api = moduleApi('iptv')
// 数字设置的范围和单位
const range = {
  port: [1024, 65535], idle_stop: [1, 120, 'min'], hls_segments: [2, 20, 'n'], hls_duration: [1, 10, 'sec'],
  timeout: [2, 60, 'sec'], mem_limit: [64, 65536, 'mb'], max_remux: [0, 500, 'n'], max_transcode: [0, 64, 'n'],
  thumb_every: [1, 60, 'min'], thumb_focus: [10, 300, 'sec'], mc_port: [1, 65535], mc_ttl: [1, 32],
}
const labelKey = (k) => (k.startsWith('mc_') ? 'out.' + k : 'set.' + k)
const tabs = computed(() => ['out', 'mc', 'run', 'thumb', 'logo', 'pl'].map((v) => ({ value: v, label: mt('set.tab_' + v) })))
const tab = ref('out')
const f = reactive({ http_ifaces: [], mc_ifaces: [], mc_proto: 'udp', thumb_auto: true, discover: true, bypass: false, bypass_nets: [], allow_nets: [], return_gw: '' })
// 固定地址、旁路模式的状态（GET /player）
const vip = ref({})
const bp = ref({})
const vipLevel = computed(() => ({ ok: 'ok', unsupported: 'warn', conflict: 'bad', error: 'bad' })[vip.value.state] || 'off')
const bpLevel = computed(() => ({ ok: 'ok', old: 'warn', error: 'bad' })[bp.value.state] || 'off')
// IPTV 服务器模式的状态（GET /player 的 server；全能网关模式下为 null）
const srvInfo = ref({})
const srv = ref(false)
async function loadVip() { try { const p = await api.get('/player'); vip.value = p.vip; bp.value = p.bypass || {}; srvInfo.value = p.server || {}; srv.value = !!p.server } catch { /* 忽略 */ } }
const allowText = ref('')
watch(allowText, (v) => { f.allow_nets = v.split(/[\s,，;；]+/).filter(Boolean) })
const srvErr = ref('')
const srvNote = computed(() => {
  const m = srvInfo.value.mgmt
  const out = (srvInfo.value.output || []).join('、') || '—'
  return mt('srv.nets_note', { out, mgmt: m?.up ? m.cidr : mt('srv.mgmt_none') })
})
// 放行和回程路由合在一行：有一项不正常就显示那一项
const srvState = computed(() => {
  const s = srvInfo.value
  if (s.inbound && s.inbound !== 'ok') return mt('srv.in_' + s.inbound)
  return mt('srv.rt_' + (s.routes || 'pending'), { n: (s.cross || []).length })
})
const srvLevel = computed(() => {
  const s = srvInfo.value
  const st = s.inbound && s.inbound !== 'ok' ? s.inbound : s.routes
  return ({ ok: 'ok', none: 'ok', old: 'warn', no_gw: 'warn', error: 'bad' })[st] || 'off'
})

// 来源网段：一行一段（也可以用逗号、空格隔开），格式由后端检查
const netsText = ref('')
watch(netsText, (v) => { f.bypass_nets = v.split(/[\s,，;；]+/).filter(Boolean) })
const bpErr = ref('')
// 打开开关时还没填网段：按外网线路所在的私网网段预填
function bypassToggled(on) {
  if (on && !netsText.value.trim()) netsText.value = (bp.value.wans || []).filter((w) => w.private).map((w) => w.cidr).join('\n')
}
const saved = ref({})
const { dirty, mark, reset } = useDirty(() => f)
const busy = ref(false)
const error = ref('')
const form = ref(null)
const ifaces = ref([])
const ifacesLoaded = ref(false) // 读到内网列表之后才判断“没有内网”，加载中不闪提示
const ifaceOptions = computed(() => ifaces.value.map((i) => ({ value: i.name, label: `${i.label}（${i.ip || '—'}）${i.up ? '' : ' · ' + mt('out.iface_down')}` })))
const lic = ref(null)

const errOf = (k) => {
  const v = f[k], [min, max] = range[k]
  return Number.isInteger(v) && v >= min && v <= max ? '' : mt('set.range_err', { min, max })
}
const hasErr = computed(() => Object.keys(range).some((k) => !(k.startsWith('thumb_') && !f.thumb_auto) && errOf(k)))

// 一行数字设置：名称、说明（带范围）、错误，右边数字 + 单位
const NumRow = defineComponent({
  props: { k: String, dep: Boolean, dis: Boolean },
  setup(p) {
    return () => {
      const [min, max, unit] = range[p.k]
      const err = !p.dis && errOf(p.k)
      const hint = mt(labelKey(p.k) + '_hint', { min, max })
      const input = h('input', {
        id: 'iptv-set-' + p.k, type: 'number', class: 'inp num', min, max, disabled: p.dis, value: f[p.k],
        onInput: (e) => { f[p.k] = e.target.value === '' ? '' : Number(e.target.value) },
      })
      return h('div', { class: ['srow', { dep: p.dep, dis: p.dis }] }, [
        h('div', { class: 'sl' }, [
          h('label', { for: 'iptv-set-' + p.k }, h('b', mt(labelKey(p.k)))),
          hint ? h('div', { class: 'help' }, [h(Icon, { name: 'info-circle', size: 13 }), h('span', hint)]) : null,
          err ? h('div', { class: 'err-t' }, err) : null,
        ]),
        h('div', { class: 'ctl' }, unit ? h('label', { class: 'unit-inp' }, [input, h('em', mt('unit.' + unit))]) : input),
      ])
    }
  },
})

async function load() {
  try {
    const [i, s, inf, g] = await Promise.all([api.get('/ifaces'), api.get('/settings'), api.get('/info'), api.get('/groups')])
    groups.value = g.map((x) => x.name)
    ifaces.value = i
    ifacesLoaded.value = true
    lic.value = inf.license
    Object.assign(f, s)
    netsText.value = (s.bypass_nets || []).join('\n')
    allowText.value = (s.allow_nets || []).join('\n')
    saved.value = { ...s }
    mark()
  } catch (e) { toastError(e) }
}
onMounted(() => { load(); loadVip() })


// 分组（频道列表地址可以按分组生成）
const groups = ref([])

// 可能让正在看电视的机顶盒断流的修改，保存前二次确认并写明影响：
// 换端口（断开正在播放的连接）、缩小能访问播放地址的网段（原来留空 = 全部）、去掉发组播的网段（这些网段停发组播）
const portChanged = computed(() => saved.value.port && f.port !== saved.value.port)
const ifaceName = (n) => ifaces.value.find((i) => i.name === n)?.label || n
const httpNarrowed = computed(() => {
  const was = saved.value.http_ifaces || []
  if (!f.http_ifaces.length) return false // 留空：全部内网都能访问
  return !was.length || was.some((n) => !f.http_ifaces.includes(n))
})
const mcRemoved = computed(() => (saved.value.mc_ifaces || []).filter((n) => !f.mc_ifaces.includes(n)))
const riskText = computed(() => {
  const parts = []
  if (portChanged.value) parts.push(mt('set.port_confirm', { port: f.port }))
  if (httpNarrowed.value) parts.push(mt('set.http_confirm', { ifaces: f.http_ifaces.map(ifaceName).join('、') }))
  if (mcRemoved.value.length) parts.push(mt('set.mc_confirm', { ifaces: mcRemoved.value.map(ifaceName).join('、') }))
  if (saved.value.discover !== false && f.discover === false) parts.push(mt('vip.off_confirm'))
  const nets = f.bypass_nets.join(',')
  if (f.bypass && (!saved.value.bypass || nets !== (saved.value.bypass_nets || []).join(','))) {
    parts.push(mt('bp.on_confirm', { nets: f.bypass_nets.join('、'), port: f.port }))
  }
  if (saved.value.bypass && !f.bypass) parts.push(mt('bp.off_confirm'))
  const removed = (saved.value.allow_nets || []).filter((n) => !f.allow_nets.includes(n))
  if (srv.value && removed.length) parts.push(mt('srv.remove_confirm', { nets: removed.join('、') }))
  return parts.join(' ')
})

// 每个数字设置在哪个页签（保存时有错误就切过去）
const TAB_OF = { port: 'out', mc_port: 'mc', mc_ttl: 'mc', thumb_every: 'thumb', thumb_focus: 'thumb' }
async function save() {
  const bad = Object.keys(range).find((k) => !(k.startsWith('thumb_') && !f.thumb_auto) && errOf(k))
  if (bad) { tab.value = TAB_OF[bad] || 'run'; return }
  // 表单里的单行 IP：组播起始地址（组播页签）、回程网关（播放输出页签）
  if (form.value && !form.value.validate()) { tab.value = srv.value && f.return_gw && !/^(\d{1,3}\.){3}\d{1,3}$/.test(f.return_gw.trim()) ? 'out' : 'mc'; return }
  error.value = ''
  bpErr.value = ''
  srvErr.value = ''
  busy.value = true
  try {
    await api.put('/settings', { ...f })
    saved.value = { ...f, bypass_nets: [...f.bypass_nets], allow_nets: [...f.allow_nets] }
    mark()
    toast(mt('set.saved'))
    setTimeout(loadVip, 1500) // 改了端口或开关：路由系统马上重设固定地址
  } catch (e) {
    // 来源网段的错误显示在网段框旁边
    const code = String(e?.code || '')
    if (srv.value && (code.startsWith('iptv.bypass') || code.startsWith('iptv.return_gw') || code === 'iptv.allow_covers')) { tab.value = 'out'; srvErr.value = errText(e) }
    else if (code.startsWith('iptv.bypass')) { tab.value = 'out'; bpErr.value = errText(e) } else error.value = errText(e)
  } finally { busy.value = false }
}
</script>

<style scoped>
/* 网段选择框和它下面“留空是什么意思”的说明上下排 */
.set-col { flex-direction: column; align-items: flex-end; }
</style>
