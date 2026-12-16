<template>
  <!-- 组件演示页：只在开发构建或带 VITE_ZQ_GALLERY=1 构建时出现（路由 /dev/gallery），不进菜单。
       用来自测公共组件在三种宽度、深浅主题下的样子，以及统一列表的新建、搜索、编辑、删除、批量、导入、导出。 -->
  <PageHeader :title="g('title')" :hint="g('hint')">
    <template #actions>
      <button type="button" class="btn" @click="toggleTheme"><Icon :name="dark ? 'sun' : 'moon'" :size="15" />{{ dark ? g('light') : g('dark') }}</button>
      <button type="button" class="btn pri" @click="openEdit()"><Icon name="plus" :size="15" />{{ g('add') }}</button>
    </template>
  </PageHeader>

  <div class="stats">
    <StatCard :label="g('s_online')" :value="hosts.filter((h) => h.enabled).length" icon="devices" variant="success" :meta="g('s_online_meta')" />
    <StatCard :label="g('s_rate')" value="128.4" unit="Mbps" icon="arrow-down" variant="primary" />
    <StatCard :label="g('s_pool')" value="86%" icon="lease" variant="warning" :meta="g('s_pool_meta')" />
    <StatCard :label="g('s_fault')" value="2" icon="alert-triangle" variant="danger" to="/dev/gallery" :meta="g('s_fault_meta')" />
    <StatCard :label="g('s_plain')" value="—" icon="clock" />
  </div>

  <div class="cols">
    <div class="card">
      <div class="card-h"><h3>{{ g('c_status') }}</h3></div>
      <div class="card-b gal-stack">
        <div class="gal-row">
          <StatusDot level="ok" pulse>{{ g('st_ok') }}</StatusDot>
          <StatusDot level="warn">{{ g('st_warn') }}</StatusDot>
          <StatusDot level="fault">{{ g('st_fault') }}</StatusDot>
          <StatusDot level="off">{{ g('st_off') }}</StatusDot>
          <StatusDot level="info">{{ g('st_info') }}</StatusDot>
        </div>
        <div class="gal-row">
          <Badge>{{ g('b_plain') }}</Badge><Badge kind="ok">{{ g('st_ok') }}</Badge><Badge kind="warn">{{ g('st_warn') }}</Badge>
          <Badge kind="bad">{{ g('st_fault') }}</Badge><Badge kind="acc" icon="lock">{{ g('b_acc') }}</Badge><Badge kind="line">{{ g('b_line') }}</Badge>
        </div>
        <div class="gal-row">
          <LinkBadge :link="false" /><LinkBadge link :speed="100" duplex="full" /><LinkBadge link :speed="1000" duplex="full" active />
          <LinkBadge link :speed="2500" media="fibre" /><LinkBadge link :speed="10000" /><LinkBadge link error />
        </div>
        <div class="gal-row">
          <WanBadge online /><WanBadge :online="false" />
          <PortIcon link active :size="36" /><PortIcon :link="false" :size="36" />
          <span class="mono">10.23.45.1</span><CopyButton text="10.23.45.1" />
          <HoverCard>
            <a href="#" @click.prevent>{{ g('hover') }}</a>
            <template #content><KV :items="[[g('f_ip'), '10.23.45.20'], [g('f_mac'), 'AA:BB:CC:00:11:22']]" label-width="72px" /></template>
          </HoverCard>
        </div>
        <div class="gal-col">
          <Meter :value="35" /><Meter :value="84" /><Meter :value="97">97 / 100</Meter>
        </div>
      </div>
    </div>
    <div class="card">
      <div class="card-h"><h3>{{ g('c_note') }}</h3></div>
      <div class="card-b gal-stack">
        <Note kind="info">{{ g('n_info') }}</Note>
        <Note kind="ok" :title="g('n_ok_t')">{{ g('n_ok') }}</Note>
        <Note kind="warn" :title="g('n_warn_t')">{{ g('n_warn') }}<template #actions><button type="button" class="btn sm">{{ g('go') }}</button></template></Note>
        <Note kind="bad">{{ g('n_bad') }}</Note>
        <Note>{{ g('n_plain') }}</Note>
        <KV :items="[[g('f_name'), g('host', { n: 1 })], [g('f_ip'), '10.23.45.20'], [g('f_mac'), 'AA:BB:CC:00:11:22', 'mac'], [g('f_note'), '']]">
          <template #mac="{ item }"><span class="mono">{{ item.value }}</span><CopyButton :text="item.value" /></template>
        </KV>
        <KV grid :items="[[g('f_ip'), '10.23.45.1'], [g('k_mask'), '255.255.255.0'], [g('k_lease'), g('k_lease_v')], [g('k_dns'), '223.5.5.5']]" />
      </div>
    </div>
  </div>

  <div class="card">
    <Tabs v-model="tab" :items="[{ value: 'a', label: g('t_a'), count: 3 }, { value: 'b', label: g('t_b'), count: 12 }, { value: 'c', label: g('t_c'), icon: 'settings' }]">
      <template #right><Seg v-model="seg" size="sm" :options="[{ value: 'rt', label: g('seg_rt') }, { value: 'd1', label: g('seg_d1') }, { value: 'd7', label: g('seg_d7') }]" /></template>
    </Tabs>
    <div class="card-b gal-stack">
      <div class="gal-row">
        <Switch v-model="sw1">{{ g('sw1') }}</Switch>
        <Switch v-model="sw2" disabled>{{ g('sw2') }}</Switch>
        <ConfirmSwitch v-model="sw3" :off-message="g('sw3_off')">{{ g('sw3') }}</ConfirmSwitch>
      </div>
      <div class="gal-row">
        <ConfirmButton :message="g('cb_msg')" :action="noop"><Icon name="trash" :size="14" />{{ g('cb') }}</ConfirmButton>
        <ConfirmButton btn-class="btn" :danger="false" :title="g('cb2_t')" :ok-text="g('cb2_ok')" :message="g('cb2_msg')" :action="noop"><Icon name="refresh" :size="15" />{{ g('cb2') }}</ConfirmButton>
        <button type="button" class="btn">{{ g('btn') }}</button><button type="button" class="btn pri">{{ g('btn_pri') }}</button>
        <button type="button" class="btn ghost">{{ g('btn_ghost') }}</button><button type="button" class="btn danger">{{ g('btn_danger') }}</button>
        <button type="button" class="btn link"><Icon name="edit" :size="14" />{{ g('btn_link') }}</button>
      </div>
      <Empty small icon="search" :title="g('empty_t')" :sub="g('empty_s')"><button type="button" class="btn sm">{{ g('go') }}</button></Empty>
    </div>
  </div>

  <ZqList ref="list" :rows="hosts" :title="g('l_title')" :sub="g('l_sub')" store-key="dev-gallery" :columns="columns" toggle-key="enabled"
    :placeholder="g('l_search')" :add-label="g('add')" :empty-text="g('l_empty')" :refs="refsOf" :importer="importer" exportable
    :enable-action="(ids) => setEnabled(ids, true)" :disable-action="(ids) => setEnabled(ids, false)" :delete-action="remove"
    :row-class="(r) => ({ 'zq-row-fault': r.fault })" @add="openEdit()" @edit="openEdit">
    <template #cell-name="{ row }"><b>{{ row.name }}</b><span class="sub2">{{ row.note }}</span></template>
    <template #cell-mac="{ value }"><span class="mono">{{ value }}</span></template>
    <template #cell-enabled="{ row }"><StatusDot :level="row.fault ? 'fault' : row.enabled ? 'ok' : 'off'">{{ row.fault ? g('st_fault') : row.enabled ? g('st_on') : g('st_off') }}</StatusDot></template>
    <template #cell-use="{ row }"><Meter :value="row.use" /></template>
  </ZqList>

  <div class="card">
    <div class="card-h"><div><h3>{{ g('c_form') }}</h3><p>{{ g('c_form_sub') }}</p></div></div>
    <div class="card-b">
      <ZqForm ref="form" class="form gal-form" @submit="saveSettings">
        <div class="row2">
          <div class="fld"><label class="req">{{ g('f_lan') }}</label><IpInput v-model="cfg.ip" kind="host" required placeholder="10.23.45.1" /></div>
          <div class="fld"><label class="req">{{ g('k_mask') }}</label><MaskSelect v-model="cfg.mask" :min="8" :max="30" required /></div>
        </div>
        <div class="row2">
          <div class="fld"><label>{{ g('k_dns') }}</label><IpInput v-model="cfg.dns" kind="server" placeholder="223.5.5.5" /><div class="help"><Icon name="info-circle" :size="13" /><span>{{ g('dns_help') }}</span></div></div>
          <div class="fld"><label>{{ g('f_mac') }}</label><MacInput v-model="cfg.mac" /></div>
        </div>
        <div class="fld"><label>{{ g('f_group') }}</label><GroupSelect v-model="cfg.group" :groups="groups" :none="g('none')" :actions="groupActions" /></div>
        <div class="fld"><label>{{ g('f_addr') }}</label><AddrList v-model="cfg.addrs" v-model:group="cfg.addrGroup" :groups="groups" :actions="groupActions" /></div>
        <div class="fld"><label>{{ g('f_time') }}</label><TimeRanges v-model="cfg.sched" /></div>
        <div class="fld"><label>{{ g('f_range') }}</label><div><DateRange v-model:from="cfg.from" v-model:to="cfg.to" v-model:from-time="cfg.ft" v-model:to-time="cfg.tt" time /></div></div>
        <div class="fld swrow"><div><label>{{ g('f_auto') }}</label><div class="help">{{ g('f_auto_h') }}</div></div><Switch v-model="cfg.auto" :label="g('f_auto')" /></div>
      </ZqForm>
    </div>
  </div>

  <div class="cols">
    <div class="card">
      <div class="card-h"><h3>{{ g('c_rate') }}</h3></div>
      <div class="card-b"><RateChart :title="g('down')" :values="rx" :stamp="stamp" /><RateChart :title="g('conns')" :values="conns" color="var(--s-conn)" :format="(v) => String(Math.round(v))" :floor="10" :stamp="stamp" /></div>
    </div>
    <div class="card">
      <div class="card-h"><h3>{{ g('c_traffic') }}</h3></div>
      <div class="card-b"><TrafficChart :rx="rx" :tx="tx" :stamp="stamp" :height="240" /></div>
    </div>
    <div class="card">
      <div class="card-h"><h3>{{ g('c_donut') }}</h3></div>
      <div class="card-b gal-stack">
        <Donut :items="donut" center="1.2 TB" :sub="g('total')" />
        <Donut :items="[]" center="0" :sub="g('total')" :empty="g('empty_t')" />
      </div>
    </div>
  </div>

  <!-- 第 3 批公共组件：卡片（图标、折叠）、轻量标签、标签输入、“更多”菜单 -->
  <div class="cols">
    <Card :title="g('c3_card')" icon="layers" :sub="g('c3_card_sub')" collapsible collapse-key="dev.gallery.c3">
      <template #actions><MoreMenu :items="moreItems" /></template>
      <div class="form">
        <div class="fld"><label>{{ g('c3_chips') }}</label>
          <div><Chip tone="ok">{{ g('c3_ok') }}</Chip><Chip tone="warn">{{ g('c3_warn') }}</Chip><Chip tone="bad">{{ g('c3_bad') }}</Chip><Chip tone="info">TCP</Chip><Chip tone="muted">{{ g('c3_muted') }}</Chip>
            <Chip tone="wan" dot>WAN1</Chip><Chip tone="lan" dot>LAN1</Chip><Chip tone="biz" dot>IPTV</Chip></div></div>
        <div class="fld"><label>{{ g('c3_free') }}</label><TagInput v-model="tags.free" free mono :validate="(v) => (/^[\w*.-]+$/.test(v) ? '' : g('c3_bad_dom'))" /></div>
        <div class="fld"><label class="req">{{ g('c3_pick') }}</label><TagInput v-model="tags.pick" :options="groups.map((x) => ({ value: x.id, label: x.name }))" required /></div>
        <div class="hint">{{ g('c3_fmt', { a: relTime(Date.now() - 3600e3), b: daysLeft(Date.now() + 418 * 864e5), c: durationText(28800), d: wan(12800) }) }}</div>
      </div>
    </Card>
    <Card :title="g('c3_kv')" icon="list" flush>
      <div class="card-b"><KV grid :items="[[g('f_ip'), '10.23.45.1'], [g('f_mac'), '00:E0:4C:68:12:A0', 'mac'], [g('s_plain'), ''], [g('f_hits'), num(1234567)], [g('f_note'), scheduleText({ days: [1, 2, 3], ranges: [{ start: '08:30', end: '17:30' }] })]]">
        <template #mac><span class="mono">00:E0:4C:68:12:A0</span> <CopyButton text="00:E0:4C:68:12:A0" /></template>
      </KV></div>
    </Card>
  </div>

  <!-- 保存栏、抽屉放在最后（固定定位，不占位置；放中间会打断卡片之间的间距规则） -->
  <SaveBar :dirty="dirty" :busy="saving" @save="saveSettings" @reset="reset" />
  <!-- 编辑抽屉 + 二级抽屉 -->
  <Drawer :open="ed.open" icon="devices" :title="ed.id ? ed.f.name || g('edit') : g('add')" :sub="ed.id ? g('ed_sub') : g('new_sub')" @close="ed.open = false">
    <DrawerSection v-if="ed.id" :title="g('overview')">
      <KV grid :items="[[g('f_ip'), ed.row.ip], [g('f_mac'), ed.row.mac], [g('f_hits'), String(ed.row.hits)]]" />
    </DrawerSection>
    <DrawerSection :title="ed.id ? g('edit') : g('settings')">
      <ZqForm ref="edForm" class="form" @submit="saveEdit">
        <div class="fld" :class="{ 'has-err': ed.err }">
          <label class="req" for="gal-name">{{ g('f_name') }}</label>
          <input id="gal-name" v-model.trim="ed.f.name" class="inp" maxlength="24" @input="ed.err = ''" />
          <div class="err-t">{{ ed.err }}</div>
        </div>
        <div class="row2">
          <div class="fld"><label class="req">{{ g('f_ip') }}</label><IpInput v-model="ed.f.ip" kind="host" required /></div>
          <div class="fld"><label>{{ g('f_mac') }}</label><MacInput v-model="ed.f.mac" /></div>
        </div>
        <div class="fld">
          <label>{{ g('f_group') }}</label>
          <div class="inl">
            <input class="inp" readonly :value="groupName(ed.f.group) || g('none')" />
            <button type="button" class="btn" @click="pick.open = true">{{ g('pick_group') }}</button>
          </div>
        </div>
        <div class="fld"><label>{{ g('f_note') }}</label><textarea v-model="ed.f.note" class="inp" rows="3" maxlength="64" /></div>
        <div class="fld swrow"><label>{{ g('st_on') }}</label><Switch v-model="ed.f.enabled" :label="g('st_on')" /></div>
      </ZqForm>
    </DrawerSection>
    <template #footer>
      <button v-if="ed.id" type="button" class="btn danger start" @click="delFromDrawer"><Icon name="trash" :size="14" />{{ g('del') }}</button>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ g('cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" @click="saveEdit">{{ g('save') }}</button>
    </template>
  </Drawer>
  <Drawer :open="pick.open" :title="g('pick_group')" :sub="g('pick_sub')" @close="pick.open = false">
    <div class="gal-pick">
      <button v-for="x in groups" :key="x.id" type="button" class="pop-it" :class="{ on: ed.f.group === x.id }" @click="ed.f.group = x.id; pick.open = false">
        <Icon name="group" :size="16" /><span class="grow">{{ x.name }}</span><span class="faint num">{{ x.entries.length }}</span>
      </button>
    </div>
    <template #footer><button type="button" class="btn ghost" @click="pick.open = false">{{ g('cancel') }}</button></template>
  </Drawer>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { i18n, t } from '../i18n'
import { dark, toggleTheme } from '../theme'
import { toast } from '../toast'
import { useDirty } from '../dirty'
import { isHostIP, isMAC, normMAC } from '../validate'
import AddrList from '../components/AddrList.vue'
import Badge from '../components/Badge.vue'
import Card from '../components/Card.vue'
import Chip from '../components/Chip.vue'
import DrawerSection from '../components/DrawerSection.vue'
import MoreMenu from '../components/MoreMenu.vue'
import TagInput from '../components/TagInput.vue'
import { daysLeft, durationText, num, relTime, scheduleText, wan } from '../format'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import CopyButton from '../components/CopyButton.vue'
import DateRange from '../components/DateRange.vue'
import Donut from '../components/Donut.vue'
import Drawer from '../components/Drawer.vue'
import Empty from '../components/Empty.vue'
import GroupSelect from '../components/GroupSelect.vue'
import HoverCard from '../components/HoverCard.vue'
import Icon from '../components/Icon.vue'
import IpInput from '../components/IpInput.vue'
import KV from '../components/KV.vue'
import LinkBadge from '../components/LinkBadge.vue'
import MacInput from '../components/MacInput.vue'
import MaskSelect from '../components/MaskSelect.vue'
import Meter from '../components/Meter.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import PortIcon from '../components/PortIcon.vue'
import RateChart from '../components/RateChart.vue'
import SaveBar from '../components/SaveBar.vue'
import Seg from '../components/Seg.vue'
import StatCard from '../components/StatCard.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import Tabs from '../components/Tabs.vue'
import TimeRanges from '../components/TimeRanges.vue'
import TrafficChart from '../components/TrafficChart.vue'
import WanBadge from '../components/WanBadge.vue'
import ZqForm from '../components/ZqForm.vue'
import ZqList from '../components/ZqList.vue'

// 演示页自己的词条（不放进正式词条文件）
i18n.global.mergeLocaleMessage('zh-CN', { gallery: {
  c3_card: '卡片与标签', c3_card_sub: '标题图标、圆形折叠按钮（状态记在浏览器里）、右侧“更多”菜单', c3_chips: '轻量标签 Chip', c3_ok: '允许', c3_warn: '白名单', c3_bad: '阻止', c3_muted: '系统',
  c3_free: '自由输入（回车、逗号、粘贴多个）', c3_pick: '下拉选择', c3_bad_dom: '域名格式不对', c3_fmt: '格式：{a} · {b} · {c} · {d}', c3_kv: '概况方格 KV（4 列）',
  m_check: '检测设置', m_disc: '断开连接', m_disc_c: '确定断开这条线路吗？', m_del: '删除',
  title: '组件演示', hint: '公共组件自测页 · 只在开发构建出现', light: '浅色', dark: '深色', add: '新建终端', edit: '编辑', settings: '设置', overview: '概况',
  s_online: '在线终端', s_online_meta: '启用中的终端', s_rate: '下行速率', s_pool: '地址池使用率', s_pool_meta: '超过 85% 会写告警', s_fault: '故障', s_fault_meta: '点击查看', s_plain: '运行时长',
  c_status: '状态与标签', st_ok: '正常', st_warn: '需要留意', st_fault: '故障', st_off: '已停用', st_info: '信息', st_on: '启用',
  b_plain: '普通', b_acc: '管理员', b_line: '未设置', hover: '悬停查看详情',
  c_note: '提示条与键值', n_info: '修改后约 3 秒内生效，对新建的连接生效。', n_ok_t: '已连接', n_ok: '线路检测正常。', n_warn_t: '地址池快用完了', n_warn: '缩短租期或扩大地址池都能缓解。', n_bad: '外网未连接：请检查网线或拨号账号。', n_plain: '没有颜色的普通说明。', go: '去处理',
  f_name: '名称', f_ip: 'IP 地址', f_mac: 'MAC', f_note: '备注', f_group: '分组', f_hits: '今日命中', f_lan: '内网地址', f_addr: '地址', f_time: '生效时间', f_range: '查询范围', f_auto: '自动更新', f_auto_h: '每天凌晨检查一次', f_use: '用量',
  k_mask: '子网掩码', k_lease: '租期', k_lease_v: '8 小时', k_dns: 'DNS 服务器', dns_help: '可以写 IP#端口', none: '不指定',
  t_a: '服务列表', t_b: '静态分配', t_c: '高级设置', seg_rt: '实时', seg_d1: '今天', seg_d7: '近 7 天',
  sw1: '开启防私接', sw2: '不可修改', sw3: '需要确认的开关', sw3_off: '关闭后不再检测，确定关闭？',
  cb: '删除', cb_msg: '确定删除这一项？删除后不能恢复。', cb2: '重启服务', cb2_t: '重启服务', cb2_ok: '重启', cb2_msg: '服务会中断约 5 秒。',
  btn: '普通按钮', btn_pri: '主按钮', btn_ghost: '次要', btn_danger: '危险操作', btn_link: '文字链接',
  empty_t: '没有符合条件的记录', empty_s: '换个关键字或筛选条件试试',
  l_title: '终端列表', l_sub: '演示统一列表：搜索、筛选、批量、导入导出、引用检查', l_search: '名称、IP、MAC', l_empty: '还没有终端',
  c_form: '设置表单', c_form_sub: '改动后底部出现保存栏', c_rate: '速率曲线', c_traffic: '流量', c_donut: '环形图', down: '下行', conns: '连接数', total: '总流量',
  ed_sub: '修改后点“保存”立即生效', new_sub: '填写后点“保存”', pick_group: '选择分组…', pick_sub: '二级抽屉：选好后回到上一层', del: '删除', cancel: '取消', save: '保存',
  host: '终端 {n}', note_n: '{n} 号房', grp_office: '办公网段', grp_guest: '客房', grp_pos: '收银机',
  err_name: '请填写名称', err_dup: '名称已存在', err_ip: 'IP 格式不正确', err_mac: 'MAC 格式不正确', err_grp: '分组不存在',
  ref_page: '分流规则', ref_item: '财务走电信', saved: '已保存', added: '已添加', enabled: '已启用 {n} 项', disabled: '已停用 {n} 项', deleted: '已删除 {n} 项',
} })
i18n.global.mergeLocaleMessage('en', { gallery: {
  c3_card: 'Cards and tags', c3_card_sub: 'Title icon, round collapse button (remembered in the browser), "More" menu on the right', c3_chips: 'Chip', c3_ok: 'Allow', c3_warn: 'Whitelist', c3_bad: 'Block', c3_muted: 'System',
  c3_free: 'Free input (Enter, comma, paste several)', c3_pick: 'Pick from list', c3_bad_dom: 'Invalid domain', c3_fmt: 'Formats: {a} · {b} · {c} · {d}', c3_kv: 'Overview grid KV (4 columns)',
  m_check: 'Check settings', m_disc: 'Disconnect', m_disc_c: 'Disconnect this line?', m_del: 'Delete',
  title: 'Component gallery', hint: 'Self-test page for shared components · dev builds only', light: 'Light', dark: 'Dark', add: 'New host', edit: 'Edit', settings: 'Settings', overview: 'Overview',
  s_online: 'Online hosts', s_online_meta: 'Enabled hosts', s_rate: 'Download', s_pool: 'Pool usage', s_pool_meta: 'Alert above 85%', s_fault: 'Faults', s_fault_meta: 'Click to view', s_plain: 'Uptime',
  c_status: 'Status and badges', st_ok: 'Normal', st_warn: 'Attention', st_fault: 'Fault', st_off: 'Disabled', st_info: 'Info', st_on: 'Enabled',
  b_plain: 'Plain', b_acc: 'Admin', b_line: 'Not set', hover: 'Hover for details',
  c_note: 'Notes and key-value', n_info: 'Takes effect in about 3 seconds for new connections.', n_ok_t: 'Connected', n_ok: 'Line check passed.', n_warn_t: 'Address pool almost full', n_warn: 'Shorten the lease or enlarge the pool.', n_bad: 'WAN is down: check the cable or PPPoE account.', n_plain: 'A plain note without color.', go: 'Fix',
  f_name: 'Name', f_ip: 'IP address', f_mac: 'MAC', f_note: 'Note', f_group: 'Group', f_hits: 'Hits today', f_lan: 'LAN address', f_addr: 'Addresses', f_time: 'Schedule', f_range: 'Range', f_auto: 'Auto update', f_auto_h: 'Checks once every night', f_use: 'Usage',
  k_mask: 'Netmask', k_lease: 'Lease', k_lease_v: '8 hours', k_dns: 'DNS server', dns_help: 'IP#port is allowed', none: 'None',
  t_a: 'Services', t_b: 'Static leases', t_c: 'Advanced', seg_rt: 'Live', seg_d1: 'Today', seg_d7: '7 days',
  sw1: 'Rogue DHCP guard', sw2: 'Read only', sw3: 'Switch with confirmation', sw3_off: 'Stop checking after turning off?',
  cb: 'Delete', cb_msg: 'Delete this item? This cannot be undone.', cb2: 'Restart service', cb2_t: 'Restart service', cb2_ok: 'Restart', cb2_msg: 'The service stops for about 5 seconds.',
  btn: 'Button', btn_pri: 'Primary', btn_ghost: 'Secondary', btn_danger: 'Danger', btn_link: 'Link',
  empty_t: 'No matching records', empty_s: 'Try another keyword or filter',
  l_title: 'Hosts', l_sub: 'Unified list demo: search, filter, bulk, import / export, reference check', l_search: 'Name, IP, MAC', l_empty: 'No hosts yet',
  c_form: 'Settings form', c_form_sub: 'A save bar appears after changes', c_rate: 'Rate', c_traffic: 'Traffic', c_donut: 'Donut', down: 'Download', conns: 'Connections', total: 'Total',
  ed_sub: 'Saved changes take effect immediately', new_sub: 'Fill in and save', pick_group: 'Choose group…', pick_sub: 'Second-level drawer: returns after picking', del: 'Delete', cancel: 'Cancel', save: 'Save',
  host: 'Host {n}', note_n: 'Room {n}', grp_office: 'Office', grp_guest: 'Guest rooms', grp_pos: 'POS',
  err_name: 'Name is required', err_dup: 'Name already exists', err_ip: 'Invalid IP address', err_mac: 'Invalid MAC address', err_grp: 'Unknown group',
  ref_page: 'Split rules', ref_item: 'Finance via ISP A', saved: 'Saved', added: 'Added', enabled: 'Enabled {n}', disabled: 'Disabled {n}', deleted: 'Deleted {n}',
} })
const g = (k, p) => t('gallery.' + k, p || {})
const tags = reactive({ free: ['*.qq.com', 'example.com'], pick: [] })
const moreItems = computed(() => [
  { label: g('m_check'), icon: 'activity', action: () => toast(g('m_check')) },
  { label: g('m_disc'), icon: 'plug-connected-x', confirm: g('m_disc_c'), action: () => wait(400).then(() => toast(g('m_disc'))) },
  { sep: true },
  { label: g('m_del'), icon: 'trash', danger: true, action: () => toast(g('m_del')) },
])
const noop = () => new Promise((r) => setTimeout(r, 400))
const wait = (ms = 300) => new Promise((r) => setTimeout(r, ms))

// ---------- 演示数据 ----------
const groups = ref([
  { id: 'office', name: g('grp_office'), entries: ['10.23.45.0/26'] },
  { id: 'guest', name: g('grp_guest'), entries: ['10.23.50.0/24', '10.23.51.0/24'] },
  { id: 'pos', name: g('grp_pos'), entries: ['10.23.45.11', '10.23.45.12', '10.23.45.13'] },
])
const groupName = (id) => groups.value.find((x) => x.id === id)?.name || ''
const hex = (n) => n.toString(16).toUpperCase().padStart(2, '0')
let seq = 0
const hosts = ref(Array.from({ length: 23 }, (_, i) => {
  const n = i + 1
  return { id: ++seq, name: g('host', { n }), ip: `10.23.45.${10 + n}`, mac: `AA:BB:CC:00:${hex(n)}:${hex(n * 7 % 256)}`, group: ['office', 'guest', 'pos', ''][i % 4],
    note: g('note_n', { n: 1200 + n }), enabled: i % 5 !== 3, hits: (n * 137) % 900, use: (n * 13) % 100, fault: n === 6 }
}))
const columns = computed(() => [
  { key: 'name', label: g('f_name') },
  { key: 'ip', label: g('f_ip'), class: 'num' },
  { key: 'mac', label: g('f_mac'), hide: 'md' },
  { key: 'group', label: g('f_group'), hide: 'sm', format: (v) => groupName(v) || '—' },
  { key: 'use', label: g('f_use'), hide: 'md', csv: (r) => r.use + '%' },
  { key: 'hits', label: g('f_hits'), class: 'r num', hide: 'sm' },
  { key: 'enabled', label: g('st_on'), csv: (r) => (r.enabled ? g('st_on') : g('st_off')) },
])
// “办公网段”分组里的终端被分流规则引用，不能删除
const refsOf = async (r) => { await wait(200); return r.group === 'office' && r.id <= 9 ? [{ page: g('ref_page'), item: g('ref_item'), to: '/dev/gallery' }] : [] }
async function setEnabled(ids, on) {
  await wait()
  hosts.value.forEach((h) => { if (ids.includes(h.id)) h.enabled = on })
  toast(on ? g('enabled', { n: ids.length }) : g('disabled', { n: ids.length }))
}
async function remove(ids) {
  await wait()
  hosts.value = hosts.value.filter((h) => !ids.includes(h.id))
  ed.open = false
  toast(g('deleted', { n: ids.length }))
}
const importer = {
  columns: [
    { key: 'name', label: g('f_name'), required: true, check: (v) => ([...v].length > 24 ? g('err_name') : '') },
    { key: 'ip', label: g('f_ip'), required: true, check: (v) => (isHostIP(v) ? '' : g('err_ip')) },
    { key: 'mac', label: g('f_mac'), check: (v) => (isMAC(v) ? '' : g('err_mac')) },
    { key: 'group', label: g('f_group'), check: (v) => (groups.value.some((x) => x.id === v || x.name === v) ? '' : g('err_grp')) },
    { key: 'note', label: g('f_note') },
  ],
  unique: 'name',
  async save(rows) {
    await wait(400)
    for (const r of rows) {
      const grp = groups.value.find((x) => x.id === r.group || x.name === r.group)?.id || ''
      hosts.value.push({ id: ++seq, name: r.name, ip: r.ip, mac: r.mac ? normMAC(r.mac) : '', group: grp, note: r.note, enabled: true, hits: 0, use: 0 })
    }
  },
}

// ---------- 编辑抽屉 ----------
const list = ref(null)
const edForm = ref(null)
const ed = reactive({ open: false, id: 0, row: {}, f: {}, err: '', busy: false })
const pick = reactive({ open: false })
function openEdit(row) {
  Object.assign(ed, { open: true, id: row?.id || 0, row: row || {}, err: '', busy: false,
    f: { name: row?.name || '', ip: row?.ip || '', mac: row?.mac || '', group: row?.group || '', note: row?.note || '', enabled: row ? row.enabled : true } })
}
async function saveEdit() {
  ed.err = ''
  const okFields = edForm.value.validate()
  if (!ed.f.name) ed.err = g('err_name')
  else if (hosts.value.some((h) => h.name === ed.f.name && h.id !== ed.id)) ed.err = g('err_dup')
  if (!okFields || ed.err) return
  ed.busy = true
  await wait(400)
  if (ed.id) Object.assign(hosts.value.find((h) => h.id === ed.id), ed.f)
  else hosts.value.unshift({ id: ++seq, ...ed.f, hits: 0, use: 0 })
  ed.busy = false
  ed.open = false
  toast(ed.id ? g('saved') : g('added'))
}
function delFromDrawer() { list.value.askDelete([ed.row]) }

// ---------- 设置表单 + 保存栏 ----------
const tab = ref('a')
const seg = ref('rt')
const sw1 = ref(true)
const sw2 = ref(false)
const sw3 = ref(true)
const form = ref(null)
const cfg = reactive({ ip: '10.23.45.1', mask: '255.255.255.0', dns: '', mac: '', group: '', addrs: ['10.23.45.20'], addrGroup: '', sched: { days: [1, 2, 3, 4, 5], ranges: [{ start: '08:00', end: '18:00' }] }, from: '', to: '', ft: '', tt: '', auto: true })
const { dirty, mark, reset } = useDirty(() => cfg)
mark()
const saving = ref(false)
async function saveSettings() {
  if (!form.value.validate()) return
  saving.value = true
  await wait(500)
  saving.value = false
  mark()
  toast(g('saved'))
}
const groupActions = {
  reload: async () => { await wait(); return [...groups.value] },
  create: async ({ name, entries }) => { await wait(); const id = 'g' + Date.now(); groups.value = [...groups.value, { id, name, entries: entries.split(/\s+/).filter(Boolean) }]; return id },
  manage: '#/dev/gallery',
}

// ---------- 图表：模拟实时数据 ----------
const wave = (n, base, amp, k) => Array.from({ length: n }, (_, i) => Math.max(0, base + amp * Math.sin((i + k) / 6) + amp * 0.4 * Math.sin((i + k) / 2.3)))
const stamp = ref(Date.now())
const rx = ref(wave(60, 80e6, 40e6, 0))
const tx = ref(wave(60, 20e6, 12e6, 3))
const conns = ref(wave(60, 900, 300, 5))
let tick = 0
const timer = setInterval(() => {
  tick++
  stamp.value = Date.now()
  rx.value = wave(60, 80e6, 40e6, tick)
  tx.value = wave(60, 20e6, 12e6, tick + 3)
  conns.value = wave(60, 900, 300, tick + 5)
}, 5000)
onBeforeUnmount(() => clearInterval(timer))
const donut = computed(() => [
  { label: 'HTTPS', value: 52, color: 'var(--s-down)', text: '624 GB' },
  { label: 'QUIC', value: 21, color: 'var(--s-up)', text: '252 GB' },
  { label: g('c_traffic'), value: 15, color: 'var(--s-conn)', text: '180 GB' },
  { label: 'DNS', value: 12, color: 'var(--s-lat)', text: '144 GB' },
])
</script>

<style scoped>
.gal-stack { display: flex; flex-direction: column; gap: 14px; }
.gal-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 14px; }
.gal-col { display: flex; flex-direction: column; gap: 8px; }
.gal-form { max-width: 720px; }
.gal-pick { display: flex; flex-direction: column; gap: 2px; }
.gal-pick .pop-it.on { background: var(--accent-soft); color: var(--accent); }
</style>
