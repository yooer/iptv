<template>
  <!-- 消息推送：告警按接收方的订阅推送到企业微信、钉钉、飞书、通用 JSON、邮件、个人微信；断网时排队，恢复后补发 -->
  <PageHeader :title="$t('menu.push')" :hint="$t('push.page_hint')" />

  <!-- 推送状态 → 接收方 → 全局设置（总开关、免打扰、合并时间窗、测试）→ 发送记录 -->
  <Card :title="$t('push.state')" icon="send">
    <KV grid :cols="3" :items="[
      [$t('push.last_sent_l'), stats.last_sent ? $t('push.sent_ok', { t: relTime(stats.last_sent) }) : $t('push.never'), 'sent'],
      [$t('push.pending_l'), $t('push.n_items', { n: stats.pending }), 'pending'],
      [$t('push.failed_l'), $t('push.n_items', { n: stats.failed }), 'failed'],
    ]">
      <template #failed><span :class="{ 'danger-t': stats.failed }">{{ $t('push.n_items', { n: stats.failed }) }}</span></template>
    </KV>
    <Note v-if="stats.last_error" kind="bad" class="pu-gap">{{ $t('push.last_error') }}{{ stats.last_error }}</Note>
  </Card>

  <ZqList ref="list" :rows="receivers" :loaded="loaded" store-key="sys.push.recv" :title="$t('push.receivers')" :sub="$t('push.receivers_sub')" icon="bell"
    collapsible collapse-key="sys.push.recv" :columns="columns" toggle-key="enabled" :placeholder="$t('push.search')" :add-label="$t('push.add')"
    :empty-text="$t('push.empty')" :empty-sub="$t('push.empty_sub')" empty-icon="bell" exportable :export-columns="ioCols" :importer="importer"
    :enable-action="(ids) => setEnabled(ids, true)" :disable-action="(ids) => setEnabled(ids, false)" :delete-action="remove" @add="open()" @edit="open">
    <template #cell-name="{ row }"><b>{{ row.name }}</b><Chip v-if="row.broken" tone="bad" class="pu-chip">{{ $t('push.broken_s') }}</Chip><Chip v-else-if="row.need_secret" tone="warn" class="pu-chip">{{ $t('push.need_secret') }}</Chip></template>
    <template #cell-target="{ row }"><span :class="{ mono: isHook(row.channel) }" :title="targetText(row)">{{ targetText(row) }}</span></template>
    <template #cell-last="{ row }">
      <span v-if="row.last">{{ relTime(row.last.ts) }} · <span :class="{ 'danger-t': row.last.state === 'failed' }">{{ stateText(row.last.state) }}</span></span>
      <span v-else>—</span>
    </template>
    <template #cell-enabled="{ row }">
      <ConfirmSwitch :model-value="row.enabled" :label="$t('push.enabled')" :off-message="$t('push.disable_confirm')" :action="(v) => toggle(row, v)" />
    </template>
    <template #ops="{ row }">
      <button type="button" class="btn link" :class="{ busy: rowTesting === row.id }" :title="$t('push.test_btn')" @click.stop="testRow(row)">
        <Icon name="send" :size="14" /><span class="t">{{ $t('push.test') }}</span>
      </button>
    </template>
  </ZqList>

  <Card :title="$t('push.global')" icon="tune" collapsible collapse-key="sys.push.global" flush>
    <template #actions><Switch v-model="g.enabled" :label="$t('push.master')" /></template>
    <div class="srows">
      <div class="srow">
        <div class="sl"><b>{{ $t('push.quiet') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.quiet_hint') }}</span></div></div>
        <div class="ctl"><Switch v-model="g.quiet.enabled" :label="$t('push.quiet')" /></div>
      </div>
      <div v-if="g.quiet.enabled" class="srow dep">
        <div class="sl">
          <label for="pu-qs">{{ $t('push.quiet_from') }}</label>
          <div v-if="quietErr" class="err-t">{{ $t('push.bad_quiet') }}</div>
        </div>
        <div class="ctl pu-quiet">
          <input id="pu-qs" v-model="g.quiet.start" type="time" class="inp pu-time" :class="{ err: quietErr }" required />
          <span class="faint">{{ $t('push.quiet_to') }}</span>
          <input v-model="g.quiet.end" type="time" class="inp pu-time" :class="{ err: quietErr }" :aria-label="$t('push.quiet_until')" required />
        </div>
      </div>
      <div class="srow">
        <div class="sl">
          <label for="pu-merge"><b>{{ $t('push.merge') }}</b></label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.merge_hint') }}</span></div>
          <div v-if="mergeErr" class="err-t">{{ $t('push.bad_merge') }}</div>
        </div>
        <div class="ctl"><label class="unit-inp pu-merge"><input id="pu-merge" v-model.number="g.merge" type="number" min="0" max="60" class="inp num" :class="{ err: mergeErr }" /><em>{{ $t('push.minutes') }}</em></label></div>
      </div>
      <div class="srow">
        <div class="sl"><b>{{ $t('push.test_all') }}</b><div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.test_all_hint') }}</span></div></div>
        <div class="ctl"><button type="button" class="btn" :class="{ busy: testingAll }" :disabled="testingAll" @click="testAll"><Icon name="send" :size="14" />{{ testingAll ? $t('push.testing') : $t('push.test_btn') }}</button></div>
      </div>
      <div v-if="gError" class="srow"><Note kind="bad" class="grow">{{ gError }}</Note></div>
    </div>
  </Card>

  <!-- 告警条件（路由系统的告警，装了路由系统且能读到时才显示）：单终端连接数告警阈值。存在路由系统配置里，经路由系统接口读写；
       和全局设置共用保存栏 -->
  <Card v-if="hasRouter && condLoaded" :title="$t('push.cond')" icon="alert-triangle" collapsible collapse-key="sys.push.cond" flush>
    <div class="srows">
      <div class="srow">
        <div class="sl">
          <label for="pu-cc"><b>{{ $t('push.conns_alert') }}</b></label>
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.conns_alert_hint') }}</span></div>
          <div v-if="ccErr" class="err-t">{{ $t('push.bad_conns_alert') }}</div>
        </div>
        <div class="ctl"><label class="unit-inp pu-cc"><input id="pu-cc" v-model.number="cond.client_conns" type="number" min="0" max="100000" step="100" class="inp num" :class="{ err: ccErr }" /><em>{{ $t('push.conns_unit') }}</em></label></div>
      </div>
      <div v-if="cError" class="srow"><Note kind="bad" class="grow">{{ cError }}</Note></div>
    </div>
  </Card>

  <ZqList server :rows="rec.rows" :total="rec.total" v-model:page="rec.page" v-model:page-size="rec.size" store-key="sys.push.rec" :loaded="rec.loaded"
    :title="$t('push.records')" :sub="$t('push.records_sub')" icon="task-log" collapsible collapse-key="sys.push.rec" :columns="recCols" :selectable="false"
    :filters="recFilters" :filter-value="rec.state" :placeholder="$t('push.rec_search')" empty-icon="task-log" :empty-text="$t('push.rec_empty')" :empty-sub="$t('push.rec_empty_sub')"
    @search="(k) => { rec.q = k; recSearch() }" @filter="(v) => { rec.state = v; recSearch() }" @page="loadRecords" @row-click="openRec">
    <template #toolbar>
      <select v-model="rec.receiver" class="sel pu-recv" :aria-label="$t('push.col_recv')" @change="recSearch">
        <option value="">{{ $t('push.rec_all_recv') }}</option>
        <option v-for="r in receivers" :key="r.id" :value="r.id">{{ r.name }}</option>
      </select>
    </template>
    <template #cell-time="{ row }"><span :title="datetime(row.sent || row.created)">{{ relTime(row.sent || row.created) }}</span></template>
    <template #cell-content="{ row }"><div class="pu-sum"><span class="sm-only faint">{{ relTime(row.sent || row.created) }} · {{ row.name }}</span><b>{{ sumHead(row) }}</b><span v-if="sumDesc(row)" class="faint">{{ sumDesc(row) }}</span></div></template>
    <template #cell-result="{ row }"><StatusDot :level="result(row)[0]">{{ result(row)[1] }}</StatusDot></template>
    <template #ops="{ row }">
      <button v-if="row.state === 'failed' || row.state === 'skipped'" type="button" class="btn link" :title="$t('push.resend')" @click.stop="resend(row)">
        <Icon name="refresh" :size="14" /><span class="t">{{ $t('push.resend') }}</span>
      </button>
    </template>
  </ZqList>

  <SaveBar :dirty="anyDirty" :busy="gBusy" @reset="gReset(); cReset()">
    <template #save>
      <ConfirmButton v-if="saved.enabled && !g.enabled" btn-class="btn pri" :disabled="!anyDirty || gBusy" :message="$t('push.off_confirm')" :action="saveGlobal">{{ $t('common.save') }}</ConfirmButton>
      <button v-else type="button" class="btn pri" :class="{ busy: gBusy }" :disabled="!anyDirty || gBusy" @click="saveGlobal">{{ $t('common.save') }}</button>
    </template>
  </SaveBar>

  <!-- 添加 / 编辑接收方：字段随渠道变化；密钥留空表示不改 -->
  <Drawer :open="ed.open" icon="bell" :title="ed.id ? ed.f.name || $t('push.edit') : $t('push.add')" :sub="$t('push.drawer_sub')" @close="ed.open = false">
    <Note v-if="ed.row?.broken" kind="warn" class="pu-gap0">{{ $t('push.broken') }}</Note>
    <Note v-else-if="ed.row?.need_secret" kind="warn" class="pu-gap0">{{ $t('push.need_secret_hint') }}</Note>
    <DrawerSection :title="$t('push.sec_settings')">
      <div class="form">
        <div class="fld" :class="{ 'has-err': ed.err.name }">
          <label class="req" for="pu-name">{{ $t('push.name') }}</label>
          <input id="pu-name" v-model.trim="ed.f.name" class="inp" maxlength="16" :placeholder="$t('push.name_ph')" @input="ed.err.name = ''" />
          <div class="err-t">{{ ed.err.name }}</div>
        </div>
        <div class="row2">
          <div class="fld">
            <label for="pu-ch">{{ $t('push.channel') }}</label>
            <select id="pu-ch" v-model="ed.f.channel" class="sel" @change="ed.err = {}">
              <option v-for="c in CHANNELS" :key="c" :value="c">{{ $t('push.ch_' + c) }}</option>
            </select>
          </div>
          <div class="fld" :class="{ 'has-err': ed.err.levels }">
            <label for="pu-lv">{{ $t('push.levels') }}</label>
            <select id="pu-lv" v-model="levelPreset" class="sel">
              <option v-for="p in LEVEL_PRESETS" :key="p" :value="p">{{ $t('push.lv_' + p) }}</option>
              <option v-if="levelPreset === 'custom'" value="custom">{{ $t('push.lv_custom', { v: levelsList(ed.f.levels) }) }}</option>
            </select>
            <div class="err-t">{{ ed.err.levels }}</div>
          </div>
        </div>

        <!-- Webhook 类 -->
        <template v-if="isHook(ed.f.channel)">
          <div class="fld" :class="{ 'has-err': ed.err.url }">
            <label class="req" for="pu-url">{{ $t('push.url') }}</label>
            <input id="pu-url" v-model.trim="ed.f.url" class="inp mono" maxlength="512" :placeholder="$t('push.url_ph_' + ed.f.channel)" @input="ed.err.url = ''" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.url_hint_' + ed.f.channel, { kw: KEYWORD }) }}</span></div>
            <div class="err-t">{{ ed.err.url }}</div>
          </div>
          <div v-if="ed.f.channel === 'dingtalk' || ed.f.channel === 'feishu'" class="fld" :class="{ 'has-err': ed.err.secret }">
            <label for="pu-secret">{{ $t('push.secret') }}</label>
            <input id="pu-secret" v-model.trim="ed.f.secret" type="password" autocomplete="new-password" class="inp mono" maxlength="128"
              :placeholder="keepSecret ? $t('push.secret_keep') : ''" :disabled="ed.f.clear_secret" @input="ed.err.secret = ''" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.secret_hint') }}</span>
              <button v-if="keepSecret || ed.f.clear_secret" type="button" class="btn link sm pu-clr" @click="ed.f.clear_secret = !ed.f.clear_secret">{{ ed.f.clear_secret ? $t('push.secret_undo') : $t('push.secret_clear') }}</button>
              <span v-if="ed.f.clear_secret" class="warn-t">{{ $t('push.secret_cleared') }}</span>
            </div>
            <div class="err-t">{{ ed.err.secret }}</div>
          </div>
        </template>

        <!-- 邮件 -->
        <template v-else-if="ed.f.channel === 'email'">
          <div class="row2 pu-hostport">
            <div class="fld" :class="{ 'has-err': ed.err.host }">
              <label class="req" for="pu-host">{{ $t('push.host') }}</label>
              <input id="pu-host" v-model.trim="ed.f.host" class="inp mono" maxlength="253" :placeholder="$t('push.host_ph')" @input="ed.err.host = ''" />
              <div class="err-t">{{ ed.err.host }}</div>
            </div>
            <div class="fld" :class="{ 'has-err': ed.err.port }">
              <label class="req" for="pu-port">{{ $t('push.port') }}</label>
              <input id="pu-port" v-model.number="ed.f.port" type="number" min="1" max="65535" class="inp num" @input="ed.err.port = ''" />
              <div class="err-t">{{ ed.err.port }}</div>
            </div>
          </div>
          <div class="fld">
            <label>{{ $t('push.security') }}</label>
            <Seg :model-value="ed.f.security" :options="[{ value: 'ssl', label: $t('push.sec_ssl') }, { value: 'starttls', label: $t('push.sec_starttls') }]" @update:model-value="setSecurity" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.security_hint') }}</span></div>
          </div>
          <div class="row2">
            <div class="fld" :class="{ 'has-err': ed.err.username }">
              <label for="pu-user">{{ $t('push.username') }}</label>
              <input id="pu-user" v-model.trim="ed.f.username" class="inp" maxlength="128" autocomplete="off" @input="ed.err.username = ''" />
              <div class="err-t">{{ ed.err.username }}</div>
            </div>
            <div class="fld" :class="{ 'has-err': ed.err.secret }">
              <label for="pu-pass">{{ $t('push.password') }}</label>
              <input id="pu-pass" v-model="ed.f.secret" type="password" autocomplete="new-password" class="inp" maxlength="128"
                :placeholder="keepSecret ? $t('push.secret_keep') : ''" @input="ed.err.secret = ''" />
              <div class="err-t">{{ ed.err.secret }}</div>
            </div>
          </div>
          <div class="help pu-help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.username_hint') }}；{{ $t('push.password_hint') }}</span></div>
          <div class="fld" :class="{ 'has-err': ed.err.from }">
            <label class="req" for="pu-from">{{ $t('push.from') }}</label>
            <input id="pu-from" v-model.trim="ed.f.from" class="inp" maxlength="254" placeholder="gateway@example.com" @input="ed.err.from = ''" />
            <div class="err-t">{{ ed.err.from }}</div>
          </div>
          <div class="fld" :class="{ 'has-err': ed.err.to }">
            <label class="req" for="pu-to">{{ $t('push.to') }}</label>
            <TagInput id="pu-to" v-model="ed.f.to" free :max="5" :validate="(v) => (isEmail(v) ? '' : $t('push.bad_email'))" @change="ed.err.to = ''" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.to_hint') }}</span></div>
            <div class="err-t">{{ ed.err.to }}</div>
          </div>
          <div class="fld swrow">
            <div><label for="pu-sv">{{ $t('push.skip_verify') }}</label><div class="hint">{{ $t('push.skip_verify_hint') }}</div></div>
            <Switch id="pu-sv" v-model="ed.f.skip_verify" :label="$t('push.skip_verify')" />
          </div>
        </template>

        <!-- 微信个人推送 -->
        <template v-else>
          <div class="fld">
            <label for="pu-prov">{{ $t('push.provider') }}</label>
            <select id="pu-prov" v-model="ed.f.provider" class="sel" @change="ed.err.secret = ''">
              <option v-for="p in providers" :key="p.id" :value="p.id">{{ provName(p.id) }}</option>
            </select>
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ $t('push.provider_hint', { site: provSite, k: $t('push.token_' + ed.f.provider) }) }}</span></div>
          </div>
          <div class="fld" :class="{ 'has-err': ed.err.secret }">
            <label :class="{ req: !keepSecret }" for="pu-token">{{ $t('push.token_' + ed.f.provider) }}</label>
            <input id="pu-token" v-model.trim="ed.f.secret" type="password" autocomplete="new-password" class="inp mono" maxlength="84"
              :placeholder="keepSecret ? $t('push.secret_keep') : ''" @input="ed.err.secret = ''" />
            <div class="err-t">{{ ed.err.secret }}</div>
          </div>
        </template>

        <div class="fld swrow"><label for="pu-en">{{ $t('push.enabled') }}</label><Switch id="pu-en" v-model="ed.f.enabled" :label="$t('push.enabled')" /></div>
      </div>
    </DrawerSection>

    <DrawerSection :title="$t('push.sec_sub')">
      <template #actions>
        <button type="button" class="btn link sm" @click="ed.f.types = events.map((e) => e.type)">{{ $t('list.all') }}</button>
        <button type="button" class="btn link sm" @click="ed.f.types = []">{{ $t('push.types_none') }}</button>
      </template>
      <div class="form">
        <div class="fld swrow">
          <div><label for="pu-rc">{{ $t('push.recover') }}</label><div class="hint">{{ $t('push.recover_hint') }}</div></div>
          <Switch id="pu-rc" v-model="ed.f.recover" :label="$t('push.recover')" />
        </div>
        <div class="fld swrow">
          <div><label for="pu-da">{{ $t('push.danger_all') }}</label><div class="hint">{{ $t('push.danger_all_hint') }}</div></div>
          <Switch id="pu-da" v-model="ed.f.danger_all" :label="$t('push.danger_all')" />
        </div>
      </div>
      <div class="tbl-wrap pu-types">
        <table class="tbl">
          <!-- 不显示告警类型的英文代码（抽屉宽度不够，会把右边的开关挤出去，负责人 11-26 真机复测提出）；代码放在鼠标提示里，排查时用 -->
          <thead><tr><th>{{ $t('push.col_alert') }}</th><th class="r">{{ $t('push.col_push') }}</th></tr></thead>
          <tbody v-for="grp in eventGroups" :key="grp.key">
            <tr class="pu-grp"><td colspan="2">{{ grp.title }}</td></tr>
            <tr v-for="ev in grp.items" :key="ev.type">
              <td class="wrap" :title="ev.type">{{ evLabel(ev) }}</td>
              <td class="r"><Switch :model-value="ed.f.types.includes(ev.type)" :label="evLabel(ev)" @update:model-value="(v) => pickType(ev.type, v)" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </DrawerSection>
    <Note v-if="ed.error" kind="bad" class="pu-gap">{{ ed.error }}</Note>
    <template #footer>
      <button v-if="ed.id" type="button" class="btn danger start" @click="list.askDelete([ed.row])"><Icon name="trash" :size="14" />{{ $t('common.delete') }}</button>
      <button type="button" class="btn" :class="{ busy: ed.testing }" :disabled="ed.testing" @click="testDrawer"><Icon name="send" :size="14" />{{ ed.testing ? $t('push.testing') : $t('push.test_btn') }}</button>
      <button type="button" class="btn ghost" @click="ed.open = false">{{ $t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy: ed.busy }" @click="save">{{ $t('common.save') }}</button>
    </template>
  </Drawer>

  <!-- 发送详情：合并的告警逐条列出 -->
  <Drawer :open="rd.open" icon="task-log" :title="$t('push.detail')" :sub="rd.r ? rd.r.name + ' · ' + $t('push.ch_' + rd.r.channel) : ''" @close="rd.open = false">
    <template v-if="rd.r">
      <DrawerSection :title="$t('push.d_overview')">
        <KV grid :items="[
          [$t('push.col_result'), '', 'result'],
          [$t('push.d_created'), datetime(rd.r.created)],
          [rd.r.sent ? $t('push.d_sent') : rd.r.held === 'retry' ? $t('push.d_next') : $t('push.d_due'), recWhen(rd.r)],
          [$t('push.d_tries'), String(rd.r.tries)],
        ]">
          <template #result><StatusDot :level="result(rd.r)[0]">{{ result(rd.r)[1] }}</StatusDot></template>
        </KV>
        <Note v-if="rd.r.error" kind="bad" class="pu-gap">{{ rd.r.error }}</Note>
      </DrawerSection>
      <DrawerSection :title="$t('push.d_items') + (rd.r.count > 1 ? ' · ' + rd.r.count : '')">
        <ul class="pu-items">
          <li v-for="(it, i) in rd.r.items" :key="i">
            <span class="faint num">{{ datetime(it.ts) }}</span>
            <Chip :tone="it.level === 'danger' ? 'bad' : it.level === 'warn' ? 'warn' : 'info'">{{ $t('push.level_' + it.level) }}</Chip>
            <b>{{ rd.r.kind === 'test' ? $t('push.sum_test') : alertType(it) }}</b>
            <span v-if="rd.r.kind !== 'test'">{{ alertDesc(it) }}</span>
          </li>
        </ul>
        <p v-if="rd.r.count > rd.r.items.length" class="faint">{{ $t('push.d_more', { n: rd.r.count - rd.r.items.length }) }}</p>
      </DrawerSection>
    </template>
    <template #footer>
      <button v-if="rd.r && (rd.r.state === 'failed' || rd.r.state === 'skipped')" type="button" class="btn start" @click="resend(rd.r)"><Icon name="refresh" :size="14" />{{ $t('push.resend') }}</button>
      <button type="button" class="btn ghost" @click="rd.open = false">{{ $t('common.close') }}</button>
    </template>
  </Drawer>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { usePoll } from '../poll'
import { get, post, put } from '../api'
import { errText, i18n, locale, t, tm } from '../i18n'
import { datetime, relTime } from '../format'
import { toast, toastError } from '../toast'
import { isHTTPURL } from '../validate'
import { loadSize } from '../pagesize'
import { session } from '../session'
import { useDirty } from '../dirty'
import { alertDesc, alertType } from '../alertfmt'
import Card from '../components/Card.vue'
import Chip from '../components/Chip.vue'
import ConfirmButton from '../components/ConfirmButton.vue'
import ConfirmSwitch from '../components/ConfirmSwitch.vue'
import Drawer from '../components/Drawer.vue'
import DrawerSection from '../components/DrawerSection.vue'
import Icon from '../components/Icon.vue'
import KV from '../components/KV.vue'
import Note from '../components/Note.vue'
import PageHeader from '../components/PageHeader.vue'
import SaveBar from '../components/SaveBar.vue'
import Seg from '../components/Seg.vue'
import StatusDot from '../components/StatusDot.vue'
import Switch from '../components/Switch.vue'
import TagInput from '../components/TagInput.vue'
import ZqList from '../components/ZqList.vue'

// 钉钉、飞书机器人“自定义关键词”：推送消息跟随设备语言（core/internal/push/send.go 的 msgText），标题含“告警”或“alert”，关键词必须与它一致
const KEYWORD = computed(() => (session.lang === 'en' ? 'alert' : '告警'))
const CHANNELS = ['wecom', 'dingtalk', 'feishu', 'json', 'email', 'wechat']
const LEVELS = ['danger', 'warn', 'info']
const LEVEL_PRESETS = ['all', 'dw', 'd']
const PRESET_LEVELS = { all: ['danger', 'warn', 'info'], dw: ['danger', 'warn'], d: ['danger'] }
// SendKey / Token 的格式（与后端 wechat.go 一致）
const TOKEN_RE = { serverchan: /^(SCT|sctp)[A-Za-z0-9]{6,80}$/, pushplus: /^[A-Za-z0-9]{16,64}$/ }
const isHook = (ch) => ['wecom', 'dingtalk', 'feishu', 'json'].includes(ch)
const isEmail = (s) => /^[^\s@<>,;"]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$/.test(String(s || '').trim()) && String(s).length <= 254
const isHost = (s) => /^[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?)*$/.test(s) && s.length <= 253

// ---------- 数据 ----------
const list = ref(null)
const loaded = ref(false)
const receivers = ref([])
const events = ref([])
const providers = ref([])
const stats = ref({ pending: 0, failed: 0, last_sent: 0, last_error: '' })
const g = reactive({ enabled: true, quiet: { enabled: false, start: '22:00', end: '08:00' }, merge: 5 })
const saved = ref({})
const { dirty: gDirty, mark: gMark, reset: gReset } = useDirty(() => g)
// 告警条件（路由系统）：单终端连接数告警阈值，0 为关闭，100–100000（与后端 netcfg.AlertSettingsInput 一致）
const hasRouter = computed(() => session.modules.some((m) => m.name === 'router'))
const cond = reactive({ client_conns: 2000 })
const condLoaded = ref(false)
const cError = ref('')
const { dirty: cDirty, mark: cMark, reset: cReset } = useDirty(() => cond)
const ccErr = computed(() => { const n = cond.client_conns; return !(Number.isInteger(n) && (n === 0 || (n >= 100 && n <= 100000))) })
const anyDirty = computed(() => gDirty.value || cDirty.value)
async function loadCond() {
  if (!hasRouter.value) return
  try {
    const d = await get('/m/router/alerts')
    cond.client_conns = d.client_conns
    condLoaded.value = true
    cMark()
  } catch { condLoaded.value = false } // 路由系统没运行或没有权限：不显示这一块
}

async function load(withSettings) {
  try {
    const d = await get('/system/push')
    receivers.value = d.receivers || []
    events.value = d.events || []
    providers.value = d.providers || []
    stats.value = d.stats
    if (withSettings || !gDirty.value) {
      Object.assign(g, { enabled: d.settings.enabled, quiet: { ...d.settings.quiet }, merge: d.settings.merge })
      saved.value = { ...d.settings }
      gMark()
    }
  } catch (e) { toastError(e) }
  loaded.value = true
}
onMounted(() => { load(true); loadCond(); loadRecords() })
// 统一轮询：页面隐藏时暂停；详情抽屉打开时不刷新记录
usePoll(() => { load(false); if (!rd.open) loadRecords() }, 10000, { immediate: false })

// ---------- 显示 ----------
// 类型代码带点，不能走 vue-i18n 的路径：直接到词条对象里按原样取
function raw(path) {
  let o = i18n.global.getLocaleMessage(locale())
  for (const k of path) o = o?.[k]
  return typeof o === 'string' ? o : null
}
function evName(ev) {
  if (ev.module === 'core') return raw(['push', 'evn', ev.type]) || ev.name
  return tm(session.modules.find((m) => m.name === ev.module), ev.name)
}
// “线路长时间掉线 / 恢复”
const evLabel = (ev) => evName(ev) + (ev.recover?.length ? ' / ' + t('push.recover_s') : '')
// 按来源分组：基座、各模块、其他
const eventGroups = computed(() => {
  const out = []
  for (const ev of events.value) {
    const key = ev.type === 'other' ? 'other' : ev.module
    let grp = out.find((x) => x.key === key)
    if (!grp) {
      const mod = session.modules.find((m) => m.name === key)
      grp = { key, title: key === 'core' ? t('push.grp_core') : key === 'other' ? t('push.grp_other') : tm(mod, mod?.title || key), items: [] }
      out.push(grp)
    }
    grp.items.push(ev)
  }
  return out
})
const provName = (id) => (['serverchan', 'pushplus'].includes(id) ? t('push.prov_' + id) : providers.value.find((p) => p.id === id)?.name || id)
const levelsList = (lv) => LEVELS.filter((l) => lv.includes(l)).map((l) => t('push.level_' + l)).join('、')
function levelsText(r) {
  const p = LEVEL_PRESETS.find((k) => PRESET_LEVELS[k].join() === LEVELS.filter((l) => r.levels.includes(l)).join())
  return p ? t('push.lv_' + p) : levelsList(r.levels)
}
// 地址里的机器人密钥只显示前 4 位
const maskURL = (u) => String(u || '').replace(/([?&][^=&#]+=)([^&#]{4})[^&#]{2,}/g, '$1$2••••').replace(/(\/hook\/)([^/?#]{4})[^/?#]{2,}/, '$1$2••••')
function targetText(r) {
  if (isHook(r.channel)) return maskURL(r.url)
  if (r.channel === 'email') return r.to.length > 1 ? t('push.mail_to_n', { to: r.to[0], n: r.to.length - 1 }) : r.to[0] || ''
  return provName(r.provider)
}
const stateText = (st) => t('push.st_' + st)
const columns = computed(() => [
  { key: 'name', label: t('push.col_name'), csv: (r) => r.name },
  { key: 'channel', label: t('push.col_channel'), hide: 'sm', format: (v) => t('push.ch_' + v) },
  { key: 'target', label: t('push.col_target'), hide: 'md', class: 'pu-target', csv: (r) => targetText(r) },
  { key: 'levels', label: t('push.col_levels'), hide: 'sm', format: (v, r) => levelsText(r) },
  { key: 'last', label: t('push.col_last'), hide: 'md', class: 'faint', csv: (r) => (r.last ? datetime(r.last.ts) + ' ' + stateText(r.last.state) : '') },
  { key: 'enabled', label: t('push.col_enabled'), csv: (r) => (r.enabled ? t('list.enabled') : t('list.disabled')) },
])

// ---------- 导入 / 导出（全部渠道；密钥列导出时为空，导入时可留空，之后在抽屉里补填） ----------
// 列：名称、方式、地址（Webhook 类）、密钥 / 密码 / Token、推送级别、启用、SMTP 服务器、端口、加密方式、账号、发件人、收件人（空格或逗号分隔）、服务商
const ioCols = computed(() => [
  { key: 'name', label: t('push.col_name'), csv: (r) => r.name },
  { key: 'channel', label: t('push.col_channel'), csv: (r) => t('push.ch_' + r.channel) },
  { key: 'url', label: t('push.url'), csv: (r) => (isHook(r.channel) ? r.url : '') },
  { key: 'secret', label: t('push.io_secret'), csv: () => '' },
  { key: 'levels', label: t('push.col_levels'), csv: (r) => levelsText(r) },
  { key: 'enabled', label: t('push.col_enabled'), csv: (r) => (r.enabled ? t('list.enabled') : t('list.disabled')) },
  { key: 'host', label: t('push.host'), csv: (r) => r.host || '' },
  { key: 'port', label: t('push.port'), csv: (r) => (r.channel === 'email' ? String(r.port) : '') },
  { key: 'security', label: t('push.security'), csv: (r) => (r.channel === 'email' ? r.security.toUpperCase() : '') },
  { key: 'username', label: t('push.username'), csv: (r) => r.username || '' },
  { key: 'from', label: t('push.from'), csv: (r) => r.from || '' },
  { key: 'to', label: t('push.to'), csv: (r) => (r.to || []).join(' ') },
  { key: 'provider', label: t('push.provider'), csv: (r) => (r.channel === 'wechat' ? provName(r.provider) : '') },
])
const norm = (v) => String(v ?? '').trim()
const chOf = (v) => CHANNELS.find((c) => c === norm(v).toLowerCase() || t('push.ch_' + c) === norm(v)) || ''
const presetOf = (v) => (norm(v) ? LEVEL_PRESETS.find((p) => t('push.lv_' + p) === norm(v) || p === norm(v)) || '' : 'all')
const provOf = (v) => providers.value.find((p) => p.id === norm(v).toLowerCase() || provName(p.id) === norm(v) || p.name === norm(v))?.id || ''
const secOf = (v) => (norm(v) ? ['ssl', 'starttls'].find((x) => x === norm(v).toLowerCase()) || '' : 'ssl')
const toList = (v) => norm(v).split(/[\s,，;；]+/).filter(Boolean)
const defaultTypes = () => events.value.filter((e) => e.default).map((e) => e.type)
// 这个渠道必填的列（导入框只对非空的值调用 check，必填在“方式”列里查；密钥都可以留空，之后补填）
function missing(row) {
  const ch = chOf(row.channel)
  const need = isHook(ch) ? ['url'] : ch === 'email' ? ['host', 'from', 'to'] : ['provider']
  const k = need.find((x) => !norm(row[x]))
  return k ? t('list.import_required', { label: ioCols.value.find((c) => c.key === k).label }) : ''
}
// 按渠道检查一行（只检查这个渠道用到的列）
const forCh = (ch, fn) => (v, row) => (chOf(row.channel) === ch || (ch === 'hook' && isHook(chOf(row.channel))) ? fn(norm(v), row) : '')
const importer = computed(() => ({
  columns: [
    { key: 'name', label: t('push.col_name'), required: true, check: (v) => (v.length <= 16 ? '' : t('errors.system.push_bad_name')) },
    { key: 'channel', label: t('push.col_channel'), required: true, check: (v, row) => (chOf(v) ? missing(row) : t('errors.system.push_bad_kind')) },
    { key: 'url', label: t('push.url'), default: '', check: forCh('hook', (v) => (isHTTPURL(v) ? '' : t('push.bad_url'))) },
    { key: 'secret', label: t('push.io_secret'), default: '', check: (v, row) => {
      const ch = chOf(row.channel)
      if (!v) return ''
      if (ch === 'dingtalk' || ch === 'feishu') return /^[\x21-\x7e]{1,128}$/.test(v) ? '' : t('errors.system.push_bad_secret')
      if (ch === 'wechat') return TOKEN_RE[provOf(row.provider)]?.test(v) ? '' : t('errors.system.push_bad_token')
      if (ch === 'email') return v.length <= 128 && !/[\x00-\x1f\x7f]/.test(v) ? '' : t('errors.system.push_bad_password')
      return ''
    } },
    { key: 'levels', label: t('push.col_levels'), default: '', check: (v) => (presetOf(v) ? '' : t('errors.system.push_bad_levels')) },
    { key: 'enabled', label: t('push.col_enabled'), default: '' },
    { key: 'host', label: t('push.host'), default: '', check: forCh('email', (v) => (isHost(v) ? '' : t('errors.system.push_bad_host'))) },
    { key: 'port', label: t('push.port'), default: '', check: forCh('email', (v) => (!v || (/^\d+$/.test(v) && +v >= 1 && +v <= 65535) ? '' : t('errors.system.push_bad_port'))) },
    { key: 'security', label: t('push.security'), default: '', check: forCh('email', (v) => (secOf(v) ? '' : t('errors.system.push_bad_security'))) },
    { key: 'username', label: t('push.username'), default: '', check: forCh('email', (v) => (!v || /^[\x21-\x7e]{1,128}$/.test(v) ? '' : t('errors.system.push_bad_user'))) },
    { key: 'from', label: t('push.from'), default: '', check: forCh('email', (v) => (isEmail(v) ? '' : t('push.bad_email'))) },
    { key: 'to', label: t('push.to'), default: '', check: forCh('email', (v) => {
      const l = toList(v)
      return !l.length ? t('errors.system.push_no_to') : l.length > 5 ? t('errors.system.push_too_many_to') : l.every(isEmail) ? '' : t('push.bad_email')
    }) },
    { key: 'provider', label: t('push.provider'), default: '', check: forCh('wechat', (v) => (provOf(v) ? '' : t('errors.system.push_bad_provider'))) },
  ],
  unique: 'name',
  example: '前台值班群,企业微信群机器人,https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…,,全部告警,启用,,,,,,,',
  hint: t('push.import_hint'),
  save: async (rows) => {
    for (const r of rows) {
      const channel = chOf(r.channel)
      const b = { name: norm(r.name), channel, secret: channel === 'json' || channel === 'wecom' ? '' : norm(r.secret),
        levels: PRESET_LEVELS[presetOf(r.levels)], types: defaultTypes(), recover: true, danger_all: true,
        enabled: !/^(否|no|false|0|停用|disabled)$/i.test(norm(r.enabled)) }
      if (isHook(channel)) b.url = norm(r.url)
      else if (channel === 'email') {
        const security = secOf(r.security)
        Object.assign(b, { host: norm(r.host), port: norm(r.port) ? +norm(r.port) : security === 'ssl' ? 465 : 587, security, username: norm(r.username), from: norm(r.from), to: toList(r.to) })
      } else b.provider = provOf(r.provider)
      await post('/system/push/receivers', b)
    }
    await load(false)
  },
}))

// ---------- 启用 / 停用、删除、测试 ----------
const body = (r) => ({ ...r, secret: '', clear_secret: false })
async function toggle(r, enabled) {
  try { await put(`/system/push/receivers/${r.id}`, { ...body(r), enabled }); await load(false) } catch (e) { toastError(e); throw e }
}
async function setEnabled(ids, enabled) {
  try {
    for (const r of receivers.value.filter((x) => ids.includes(x.id))) await put(`/system/push/receivers/${r.id}`, { ...body(r), enabled })
  } finally { load(false) }
}
async function remove(ids) {
  await post('/system/push/receivers/delete', { ids })
  if (ids.includes(ed.id)) ed.open = false
  await load(false)
}
const rowTesting = ref('')
async function testRow(r) {
  rowTesting.value = r.id
  try {
    await post('/system/push/test', body(r))
    toast(t('push.test_one_ok', { n: r.name }))
  } catch (e) { toastError(e) } finally { rowTesting.value = ''; loadRecords() }
}
const testingAll = ref(false)
async function testAll() {
  const on = receivers.value.filter((r) => r.enabled)
  if (!on.length) { toast(t('push.test_none'), 'danger'); return }
  testingAll.value = true
  const bad = []
  for (const r of on) {
    try { await post('/system/push/test', body(r)) } catch (e) { bad.push(`${r.name}（${errText(e)}）`) }
  }
  testingAll.value = false
  if (bad.length) toast(t('push.test_all_part', { ok: on.length - bad.length, bad: bad.length, list: bad.join('；') }), 'danger')
  else toast(t('push.test_all_ok', { n: on.length }))
  loadRecords()
  load(false)
}

// ---------- 全局设置 ----------
const gBusy = ref(false)
const gError = ref('')
const quietErr = computed(() => g.quiet.enabled && (!g.quiet.start || !g.quiet.end || g.quiet.start === g.quiet.end))
const mergeErr = computed(() => !Number.isInteger(g.merge) || g.merge < 0 || g.merge > 60)
async function saveGlobal() {
  if ((gDirty.value && (quietErr.value || mergeErr.value)) || (cDirty.value && ccErr.value)) return
  gError.value = cError.value = ''
  gBusy.value = true
  try {
    if (gDirty.value) {
      try {
        await put('/system/push', { enabled: g.enabled, quiet: { ...g.quiet }, merge: g.merge })
      } catch (e) { gError.value = errText(e); return }
      await load(true)
    }
    if (cDirty.value) {
      try {
        await put('/m/router/alerts', { client_conns: cond.client_conns })
      } catch (e) { cError.value = errText(e); return }
      cMark()
    }
    toast(t('common.saved'))
  } finally { gBusy.value = false }
}

// ---------- 添加 / 编辑接收方 ----------
const ed = reactive({ open: false, id: '', row: null, busy: false, testing: false, error: '', err: {}, f: {} })
function open(r) {
  const f = { name: '', channel: 'wecom', enabled: true, url: '', secret: '', clear_secret: false, host: '', port: 465, security: 'ssl', username: '', from: '', to: [],
    skip_verify: false, provider: providers.value[0]?.id || 'serverchan', levels: ['danger', 'warn', 'info'], types: defaultTypes(), recover: true, danger_all: true }
  if (r) Object.assign(f, JSON.parse(JSON.stringify(r)), { secret: '', clear_secret: false })
  if (!f.port) f.port = f.security === 'starttls' ? 587 : 465
  if (!f.security) f.security = 'ssl'
  if (!f.provider) f.provider = providers.value[0]?.id || 'serverchan'
  if (!f.to) f.to = []
  delete f.last
  delete f.secret_set
  delete f.broken
  Object.assign(ed, { open: true, id: r?.id || '', row: r || null, error: '', err: {}, f })
}
// 编辑时渠道没变、已保存密钥：留空表示不改
const keepSecret = computed(() => !!ed.row?.secret_set && ed.row.channel === ed.f.channel && !ed.row.broken)
const provSite = computed(() => providers.value.find((p) => p.id === ed.f.provider)?.site || '')
const levelPreset = computed({
  get: () => LEVEL_PRESETS.find((p) => PRESET_LEVELS[p].join() === LEVELS.filter((l) => (ed.f.levels || []).includes(l)).join()) || 'custom',
  set: (v) => { if (PRESET_LEVELS[v]) ed.f.levels = [...PRESET_LEVELS[v]] },
})
function setSecurity(v) {
  // 端口还是另一种方式的默认端口时一起改
  if ((v === 'ssl' && ed.f.port === 587) || (v === 'starttls' && ed.f.port === 465)) ed.f.port = v === 'ssl' ? 465 : 587
  ed.f.security = v
}
function pickType(type, on) {
  const s = new Set(ed.f.types)
  if (on) s.add(type)
  else s.delete(type)
  ed.f.types = events.value.map((e) => e.type).filter((x) => s.has(x)).concat([...s].filter((x) => !events.value.some((e) => e.type === x)))
}
// 前端校验（后端还会再校验一次）
function check() {
  const f = ed.f, err = {}
  if (!f.name) err.name = t('validate.required')
  else if (receivers.value.some((r) => r.id !== ed.id && r.name === f.name)) err.name = t('errors.system.push_dup_name')
  if (!f.levels.length) err.levels = t('push.pick_level')
  if (isHook(f.channel)) {
    if (!f.url) err.url = t('validate.required')
    else if (!isHTTPURL(f.url)) err.url = t('push.bad_url')
    if (['dingtalk', 'feishu'].includes(f.channel) && f.secret && !/^[\x21-\x7e]{1,128}$/.test(f.secret)) err.secret = t('errors.system.push_bad_secret')
  } else if (f.channel === 'email') {
    if (!f.host) err.host = t('validate.required')
    else if (!isHost(f.host)) err.host = t('errors.system.push_bad_host')
    if (!Number.isInteger(f.port) || f.port < 1 || f.port > 65535) err.port = t('errors.system.push_bad_port')
    if (f.username && !/^[\x21-\x7e]{1,128}$/.test(f.username)) err.username = t('errors.system.push_bad_user')
    if (/[\x00-\x1f\x7f]/.test(f.secret)) err.secret = t('errors.system.push_bad_password')
    if (!f.from) err.from = t('validate.required')
    else if (!isEmail(f.from)) err.from = t('push.bad_email')
    if (!f.to.length) err.to = t('errors.system.push_no_to')
  } else if (!f.secret && !keepSecret.value) err.secret = t('validate.required')
  else if (f.secret && !TOKEN_RE[f.provider]?.test(f.secret)) err.secret = t('push.bad_token')
  ed.err = err
  return !Object.keys(err).length
}
// 只提交当前渠道用到的字段
function reqBody() {
  const f = ed.f
  const b = { id: ed.id, name: f.name, channel: f.channel, enabled: f.enabled, secret: f.secret, clear_secret: f.clear_secret,
    levels: f.levels, types: f.types, recover: f.recover, danger_all: f.danger_all }
  if (isHook(f.channel)) b.url = f.url
  else if (f.channel === 'email') Object.assign(b, { host: f.host, port: f.port, security: f.security, username: f.username, from: f.from, to: f.to, skip_verify: f.skip_verify })
  else b.provider = f.provider
  return b
}
async function save() {
  if (!check()) return
  ed.error = ''
  ed.busy = true
  try {
    if (ed.id) await put(`/system/push/receivers/${ed.id}`, reqBody())
    else await post('/system/push/receivers', reqBody())
    ed.open = false
    toast(t('common.saved'))
    load(false)
  } catch (e) { ed.error = errText(e) } finally { ed.busy = false }
}
async function testDrawer() {
  if (!check()) return
  ed.error = ''
  ed.testing = true
  try {
    await post('/system/push/test', reqBody())
    toast(t('push.test_one_ok', { n: ed.f.name }))
  } catch (e) { ed.error = errText(e) } finally { ed.testing = false; loadRecords() }
}

// ---------- 发送记录（后端分页） ----------
const rec = reactive({ rows: [], total: 0, counts: {}, page: 1, size: loadSize('sys.push.rec'), state: 'all', receiver: '', q: '', loaded: false })
const recFilters = computed(() => [{ value: 'all', label: t('push.all'), count: rec.counts.all || 0 },
  ...['sent', 'failed', 'pending', 'skipped'].map((s) => ({ value: s, label: t('push.st_' + s), count: rec.counts[s] || 0 }))])
const recCols = computed(() => [
  { key: 'time', label: t('push.col_time'), class: 'num', hide: 'sm' },
  { key: 'name', label: t('push.col_recv'), hide: 'sm' },
  { key: 'content', label: t('push.col_content'), class: 'wrap pu-content' },
  { key: 'result', label: t('push.col_result') },
  { key: 'error', label: t('push.col_error'), hide: 'md', class: 'faint wrap pu-err' },
])
function recSearch() { rec.page = 1; loadRecords() }
async function loadRecords() {
  const q = new URLSearchParams({ limit: rec.size, offset: (rec.page - 1) * rec.size })
  if (rec.state !== 'all') q.set('state', rec.state)
  if (rec.receiver) q.set('receiver', rec.receiver)
  if (rec.q) q.set('q', rec.q)
  try {
    const r = await get('/system/push/records?' + q)
    rec.rows = r.items || []
    rec.total = r.total
    rec.counts = r.counts || {}
  } catch (e) { toastError(e) }
  rec.loaded = true
}
function sumHead(r) {
  if (r.kind === 'test') return t('push.sum_test')
  if (r.kind === 'quiet') return t('push.sum_quiet', { n: r.count })
  const name = alertType(r.items[0] || { type: r.type, level: r.level })
  return r.count > 1 ? t('push.sum_n', { name, n: r.count }) : name
}
const sumDesc = (r) => (r.kind === 'test' || r.kind === 'quiet' || !r.items[0] ? '' : alertDesc(r.items[0]))
const hm = (ts) => { const d = new Date(ts * 1000); return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}` }
function result(r) {
  if (r.state === 'sent') return ['ok', t('push.st_sent')]
  if (r.state === 'failed') return ['fault', t('push.st_failed')]
  if (r.state === 'skipped') return ['off', t('push.st_skipped')]
  if (r.held === 'merge') return ['info', t('push.held_merge')]
  if (r.held === 'quiet') return ['info', t('push.held_quiet', { t: hm(r.due) })]
  if (r.held === 'retry') return ['warn', t('push.held_retry', { n: r.tries })]
  return ['info', t('push.st_pending')]
}
// 详情里的“发送时间 / 下次重试 / 计划发送”
function recWhen(r) {
  const ts = r.sent || (r.held === 'retry' ? r.next : r.due)
  return ts ? datetime(ts) : '—'
}
async function resend(r) {
  try {
    await post(`/system/push/records/${r.id}/resend`)
    toast(t('push.resend_ok'))
    rd.open = false
  } catch (e) { toastError(e) }
  loadRecords()
  load(false)
}
const rd = reactive({ open: false, r: null })
function openRec(r) { Object.assign(rd, { open: true, r }) }
</script>

<style scoped>
.pu-gap { margin-top: 12px; }
.pu-gap0 { margin-bottom: 12px; }
.pu-chip { margin-left: 6px; }
.pu-quiet { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.pu-time { width: 120px; }
.pu-merge { width: 140px; }
.pu-cc { width: 160px; }
.pu-recv { width: auto; max-width: 180px; }
.pu-clr { margin-left: 6px; }
.pu-help { margin-top: -6px; }
.pu-hostport { grid-template-columns: 1fr 120px; }
.pu-sum { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.pu-sum > span { overflow-wrap: anywhere; }
:deep(td.pu-content) { min-width: 200px; max-width: 520px; }
@media (max-width: 760px) { :deep(td.pu-content) { min-width: 0; } }
:deep(td.pu-err) { max-width: 260px; overflow-wrap: anywhere; }
:deep(td.pu-target) { max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pu-types { margin-top: 12px; }
.pu-grp td { background: var(--surface-2); color: var(--text-2); font-size: 12px; font-weight: 500; }
.pu-items { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.pu-items li { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; overflow-wrap: anywhere; }
</style>
