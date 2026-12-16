<template>
  <!-- 给机顶盒、播放器用的频道列表地址：可按分组；每条可复制、可显示二维码（电视、手机扫码或照着输入）。
       最上面是我们的电视播放器安装包（网关上有时）：盒子浏览器打开地址下载安装，或电脑下载后 U 盘拷过去。
       服务设置的“频道列表地址”页签和运行状态、频道管理的“频道列表地址”抽屉共用 -->
  <div class="srows">
    <div class="srow">
      <div class="sl"><b>{{ mt('set.pl_group') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('set.pl_group_hint') }}</span></div></div>
      <div class="ctl">
        <select v-model="group" class="sel" :aria-label="mt('set.pl_group')">
          <option value="">{{ mt('ch.all_groups') }}</option>
          <option v-for="g in groups" :key="g" :value="g">{{ g }}</option>
        </select>
      </div>
    </div>
    <!-- 网关地址：从内网 / VLAN 的地址里选（远程登录、从管理网段登录时，浏览器地址栏的地址机顶盒用不了） -->
    <div v-if="hosts.length > 1" class="srow">
      <div class="sl"><b>{{ mt('pl.host') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('pl.host_hint') }}</span></div></div>
      <div class="ctl">
        <select v-model="host" class="sel" :aria-label="mt('pl.host')">
          <option v-for="h in hosts" :key="h.ip" :value="h.ip">{{ h.label }}</option>
        </select>
      </div>
    </div>
    <!-- 电视播放器安装包：地址跟着上面选的网关地址 -->
    <div v-if="apk" class="srow pl-row">
      <div class="sl"><b>{{ mt('pl.player') }}</b><span class="faint pl-ver">{{ mt('pl.player_ver', { v: apk.version_name, size: bytes(apk.size) }) }}</span>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('pl.player_hint') }}</span></div></div>
      <div class="pl-ctl">
        <div class="inl pl-inl">
          <input class="inp mono pl-url" :value="apkUrl" readonly :aria-label="mt('pl.player')" />
          <CopyButton :text="apkUrl" />
          <button type="button" class="icon-btn" :class="{ on: qr === 'apk' }" :title="mt('pl.qr')" :aria-label="mt('pl.qr')" @click="qr = qr === 'apk' ? '' : 'apk'">
            <Icon name="qr" :size="16" />
          </button>
          <a class="btn sm" :href="apkUrl" download="zq-player.apk"><Icon name="download" :size="14" />{{ mt('pl.player_download') }}</a>
        </div>
        <div v-if="qr === 'apk'" class="pl-qr"><QrCode :text="apkUrl" :size="160" :alt="mt('pl.player')" /></div>
      </div>
    </div>
    <!-- 地址一行一条：名称在上、地址框占满整行，长地址也能看全。第一条是推荐的，其余收在“其他格式”里 -->
    <div v-for="(u, i) in shown" :key="u.key" class="srow pl-row">
      <div class="sl"><b>{{ mt('set.pl_' + u.key) }}</b><Badge v-if="i === 0" kind="ok" class="pl-rec">{{ mt('pl.recommended') }}</Badge>
        <div v-if="i === 0" class="help"><span>{{ mt('pl.recommended_hint') }}</span></div></div>
      <div class="pl-ctl">
        <div class="inl pl-inl">
          <input class="inp mono pl-url" :value="u.url" readonly :aria-label="mt('set.pl_' + u.key)" />
          <CopyButton :text="u.url" />
          <button type="button" class="icon-btn" :class="{ on: qr === u.key }" :title="mt('pl.qr')" :aria-label="mt('pl.qr')" @click="qr = qr === u.key ? '' : u.key">
            <Icon name="qr" :size="16" />
          </button>
        </div>
        <div v-if="qr === u.key" class="pl-qr"><QrCode :text="u.url" :size="160" :alt="mt('set.pl_' + u.key)" /></div>
      </div>
    </div>
    <div class="srow">
      <button type="button" class="btn sm ghost" @click="more = !more">
        <Icon :name="more ? 'chevron-up' : 'chevron-down'" :size="14" />{{ more ? mt('pl.less') : mt('pl.more', { n: urls.length - 1 }) }}
      </button>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { Badge, CopyButton, Icon, QrCode, bytes, moduleApi, moduleT } from '@zq/sdk'

// port：输出端口；groups：分组名（按顺序）
const props = defineProps({ port: Number, groups: { type: Array, default: () => [] } })
const mt = moduleT('iptv')
const group = ref('')
const qr = ref('') // 正在显示二维码的那一条
const more = ref(false) // 展开其他格式
const api = moduleApi('iptv')

// 网关地址：内网、VLAN 的地址（取不到时，比如前台没有这个权限，用浏览器地址栏的主机）。
// 默认选浏览器正在用的那个（如果它是内网地址），否则第一个内网地址
const ifaces = ref([])
const host = ref(location.hostname)
const VIP = '198.19.255.254' // 固定地址：路由系统转到输出端口，端口改了也不变（生效时排第一个、默认选它）
const vipOk = ref(false)
const apk = ref(null) // 网关上的播放器安装包 {version_name, size}，没有时为空
const wans = ref([]) // 旁路模式开着时的外网线路地址：外网侧的电视盒子用它们
const mgmt = ref(null) // IPTV 服务器模式的管理口地址：管理口网段（办公网）里的电脑用它
const domain = ref('') // 内网域名（iptv.internal）：盒子 DNS 用网关时才解析得了，所以排在固定地址后面，不默认选
const hosts = computed(() => {
  const list = ifaces.value.filter((x) => x.ip).map((x) => ({ ip: x.ip, label: `${x.label || x.name}：${x.ip}` }))
  for (const w of wans.value) list.push({ ip: w.ip, label: mt('bp.host_wan', { label: w.label || w.name, ip: w.ip }) })
  if (mgmt.value?.ip && !list.some((x) => x.ip === mgmt.value.ip)) list.push({ ip: mgmt.value.ip, label: mt('srv.host_mgmt', { ip: mgmt.value.ip }) })
  if (domain.value) list.unshift({ ip: domain.value, label: mt('pl.host_domain', { name: domain.value }) })
  if (vipOk.value) list.unshift({ ip: VIP, label: mt('pl.host_vip', { ip: VIP }) })
  if (!list.some((x) => x.ip === location.hostname)) list.push({ ip: location.hostname, label: mt('pl.host_browser', { host: location.hostname }) })
  return list
})
onMounted(async () => {
  try {
    ifaces.value = await api.get('/ifaces')
    if (!ifaces.value.some((x) => x.ip === location.hostname)) host.value = ifaces.value.find((x) => x.ip)?.ip || location.hostname
    const pl = await api.get('/player')
    apk.value = pl.apk || null
    const vip = pl.vip
    vipOk.value = vip?.state === 'ok'
    domain.value = (vipOk.value && vip.domain) || ''
    if (pl.bypass?.on) wans.value = (pl.bypass.wans || []).filter((w) => w.private)
    if (pl.server?.mgmt?.up) mgmt.value = pl.server.mgmt
    if (vipOk.value) host.value = VIP
  } catch { /* 前台没有权限：用浏览器地址栏的主机 */ }
})

// 地址用选好的网关地址 + 输出端口；选了分组时频道列表只含这个分组（节目单不分组）
const base = computed(() => (host.value === VIP || host.value === domain.value ? `http://${host.value}` : `http://${host.value}:${props.port || 5678}`))
const apkUrl = computed(() => `${base.value}/player.apk`)
const urls = computed(() => {
  const b = base.value
  const q = (type) => {
    const p = new URLSearchParams()
    if (type) p.set('type', type)
    if (group.value) p.set('group', group.value)
    const s = p.toString()
    return s ? '?' + s : ''
  }
  return [
    { key: 'm3u_ts', url: `${b}/playlist.m3u${q('')}` }, { key: 'm3u_hls', url: `${b}/playlist.m3u${q('hls')}` },
    { key: 'txt_ts', url: `${b}/playlist.txt${q('')}` }, { key: 'txt_hls', url: `${b}/playlist.txt${q('hls')}` },
    { key: 'm3u_mc', url: `${b}/playlist.m3u${q('multicast')}` }, { key: 'txt_mc', url: `${b}/playlist.txt${q('multicast')}` },
    { key: 'epg', url: `${b}/epg.xml.gz` }, { key: 'epg_plain', url: `${b}/epg.xml` },
  ]
})
const shown = computed(() => (more.value ? urls.value : urls.value.slice(0, 1)))
</script>

<style scoped>
.pl-row { flex-direction: column; align-items: stretch; gap: 6px; }
/* 公共样式里 .sl 是 flex: 1 1 240px（左右排时指宽度）；这里改成上下排，不改的话 240px 变成高度，标题下空一大块 */
.pl-row > .sl { flex: none; }
.pl-ctl { display: flex; flex-direction: column; }
.pl-inl { width: 100%; flex-wrap: wrap; } /* 手机宽度放不下时“下载”按钮换到下一行，不撑出横向滚动 */
.pl-url { flex: 1 1 180px; min-width: 0; }
.pl-qr { margin-top: var(--sp-3); align-self: flex-end; }
.pl-rec { align-self: flex-start; } /* 上下排时不拉满整行 */
.pl-ver { margin-left: var(--sp-2); font-size: var(--fs-12); }
</style>
