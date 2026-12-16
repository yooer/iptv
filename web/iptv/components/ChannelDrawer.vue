<template>
  <!-- 添加 / 修改频道：一页分节（基本、播放状态、节目源、处理、运行与重连、输出、播放地址），修改时可以诊断 -->
  <Drawer :open="open" icon="channels" size="wide" :title="id ? f.name || mt('ch.edit_title') : mt('ch.add')" :sub="id ? mt('ch.edit_sub') : mt('ch.add_sub')" @close="emit('close')">
    <ZqForm ref="formEl" class="form" @submit="save">
      <DrawerSection :title="mt('tab.basic')">
        <div class="row2">
          <div class="fld">
            <label for="ch-no">{{ mt('ch.no') }}</label>
            <input id="ch-no" v-model.number="f.no" type="number" min="0" max="9999" class="inp num" :placeholder="mt('ch.no_none')" />
          </div>
          <div class="fld">
            <label for="ch-group">{{ mt('ch.group') }}</label>
            <select id="ch-group" v-model="f.group" class="sel">
              <option value="">{{ mt('grp.none') }}</option>
              <option v-for="g in groupChoices" :key="g" :value="g">{{ g }}</option>
              <option :value="NEW_GROUP">{{ mt('grp.new_option') }}</option>
            </select>
            <input v-if="f.group === NEW_GROUP" id="ch-newgroup" v-model.trim="newGroup" class="inp grp-new" maxlength="32" :placeholder="mt('grp.new_ph')" :aria-label="mt('grp.new_ph')" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('grp.form_hint') }}</span></div>
          </div>
        </div>
        <div class="fld" :class="{ 'has-err': nameErr }">
          <label class="req" for="ch-name">{{ mt('ch.name') }}</label>
          <input id="ch-name" v-model.trim="f.name" class="inp" maxlength="32" placeholder="CCTV-1" @input="nameErr = ''" />
          <div class="err-t">{{ nameErr }}</div>
        </div>
        <div class="row2">
          <div class="fld">
            <label>{{ mt('logo.title') }}</label>
            <div class="inl ch-logo">
              <img v-if="logo" :src="logo" alt="" @error="logo = ''" />
              <span v-else class="ch-avatar" aria-hidden="true">{{ initial }}</span>
              <label class="btn sm" :class="{ disabled: !id }" :title="id ? '' : mt('logo.after_save')">
                <Icon name="upload" :size="14" />{{ mt('logo.upload') }}
                <input type="file" accept="image/png,image/jpeg,image/gif,image/webp" class="ch-file" :disabled="!id" @change="uploadLogo" />
              </label>
              <button type="button" class="btn sm" :class="{ on: libOpen }" :disabled="!id" :title="id ? '' : mt('logo.after_save')" @click="libOpen = !libOpen">
                <Icon name="grid" :size="14" />{{ mt('logo.lib') }}
              </button>
              <ConfirmButton v-if="logoSrc === 'upload'" btn-class="btn sm link danger" :message="mt('logo.delete_confirm')" :action="deleteLogo">{{ mt('logo.delete') }}</ConfirmButton>
            </div>
            <div v-if="logoSrc" class="hint">{{ mt('logo.src_' + logoSrc, { key: logoLib }) }}</div>
            <LogoPicker v-if="libOpen && id" :id="id" :name="f.name" :current="logoKey" @changed="logoChanged" />
            <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('logo.hint') }}</span></div>
          </div>
          <div class="fld">
            <label for="ch-epg">{{ mt('epg.match') }}</label>
            <select id="ch-epg" v-model="epgId" class="sel">
              <option value="">{{ mt('epg.auto') }}</option>
              <option value="-">{{ mt('epg.none') }}</option>
              <option v-if="epgId && epgId !== '-'" :value="epgId">{{ mt('epg.manual_of', { id: epgId.split('/').pop() }) }}</option>
            </select>
            <div v-if="epgMatch" class="hint">{{ mt('epg.current_match', { name: epgMatch.epg_name, how: mt('how.' + epgMatch.how) }) }}</div>
            <div class="hint">{{ mt('epg.match_hint') }}</div>
          </div>
        </div>
      </DrawerSection>

      <!-- 播放状态（用户 2026-11-17 嫌名称下面紧挨两个开关太挤）：单独一节，写法同“码流智能纠正”——名称 + 带图标的说明，开关在右边 -->
      <DrawerSection :title="mt('ch.sec_state')">
        <div class="fld swrow">
          <div><label for="ch-enabled">{{ mt('ch.enabled') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.enabled_hint') }}</span></div></div>
          <Switch id="ch-enabled" v-model="f.enabled" :label="mt('ch.enabled')" />
        </div>
        <!-- 显示在频道列表：关掉后不进频道列表地址、播放器和节目单，自己的播放地址、组播照常（如宣传片只给大堂屏用） -->
        <div class="fld swrow">
          <div><label for="ch-listed">{{ mt('ch.listed') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.listed_hint') }}</span></div></div>
          <Switch id="ch-listed" v-model="listed" :label="mt('ch.listed')" />
        </div>
      </DrawerSection>

      <DrawerSection :title="mt('ch.sources')">
        <!-- 直连（用户 2026-12-08）：频道列表直接写这个地址（运营商单播），播放端自己去连，网关不转发；只能一个 http/https/rtsp 地址 -->
        <div class="fld swrow">
          <div><label for="ch-direct">{{ mt('ch.direct') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.direct_hint') }}</span></div></div>
          <Switch id="ch-direct" v-model="f.direct" :label="mt('ch.direct')" />
        </div>
        <div v-if="f.direct" class="fld" :class="{ 'has-err': directErr }">
          <label class="req" for="ch-direct-url">{{ mt('ch.direct_url') }}</label>
          <input id="ch-direct-url" v-model.trim="f.sources[0].url" class="inp mono" placeholder="http://10.0.0.1/PLTV/1/224/3221225618/index.m3u8" />
          <div v-if="directErr" class="err-t">{{ directErr }}</div>
          <div v-else class="hint">{{ mt('ch.direct_url_hint') }}</div>
        </div>
        <template v-else>
        <div v-for="(s, i) in f.sources" :key="i" class="ch-src">
          <span class="faint ch-src-k">{{ i ? mt('ch.backup_n', { n: i }) : mt('ch.main') }}</span>
          <div class="ch-src-b">
            <div class="inl">
              <input v-model.trim="s.url" class="inp mono grow" placeholder="rtp://239.3.1.1:8000" :aria-label="mt('ch.source')" />
              <button type="button" class="icon-btn" :disabled="i === 0" :title="mt('order.up')" :aria-label="mt('order.up')" @click="moveSrc(i, -1)"><Icon name="chevron-up" :size="15" /></button>
              <button type="button" class="icon-btn" :disabled="i === f.sources.length - 1" :title="mt('order.down')" :aria-label="mt('order.down')" @click="moveSrc(i, 1)"><Icon name="chevron-down" :size="15" /></button>
              <button type="button" class="btn sm ghost" :class="{ on: vidRow === i }" @click="vidRow = vidRow === i ? -1 : i"><Icon name="player-play" :size="14" />{{ mt('vid.use') }}</button>
              <button type="button" class="icon-btn" :disabled="f.sources.length === 1" :title="t('common.delete')" :aria-label="t('common.delete')" @click="f.sources.splice(i, 1)"><Icon name="trash" :size="15" /></button>
            </div>
            <!-- 视频文件做节目源：从已上传的视频里选，地址写成 video://<ID>；上传、管理在“视频文件”抽屉 -->
            <div v-if="vidRow === i" class="inl">
              <select class="sel grow" :value="videoId(s.url)" :aria-label="mt('vid.pick_src')" @change="(e) => pickVideo(s, e.target.value)">
                <option value="">{{ videos.length ? mt('vid.choose') : mt('vid.none_yet') }}</option>
                <option v-for="v in videos" :key="v.id" :value="v.id">{{ v.name }}（{{ durationText(Math.round(v.duration)) }}）</option>
              </select>
              <button type="button" class="btn sm ghost" @click="emit('videos')">{{ mt('vid.manage') }}</button>
            </div>
            <div v-if="videoId(s.url)" class="hint ch-src-tip">
              {{ videoName(s.url) ? mt('vid.src_of', { name: videoName(s.url) }) : mt('vid.src_missing') }}
            </div>
            <select v-else v-model="s.bind" class="sel" :aria-label="mt('ch.bind')">
              <option value="">{{ mt('ch.bind_auto') }}</option>
              <optgroup :label="mt('ch.bind_uplink')">
                <option v-for="d in uplinkDevs" :key="d" :value="'if:' + d">{{ mt('ch.bind_uplink_of', { dev: d }) }}</option>
              </optgroup>
              <optgroup :label="mt('ch.bind_wan')">
                <option v-for="w in net.wans" :key="w.name" :value="'wan:' + w.name">{{ w.label }}</option>
              </optgroup>
            </select>
            <!-- 组播源：只有一个上联接口时自动选上；没有上联或有多个时当场提示，不用等保存 -->
            <div v-if="isMc(s.url) && !uplinkDevs.length" class="danger-t ch-src-tip">
              {{ mt('ch.mc_need_uplink') }} <a href="#/m/iptv/uplinks" @click="emit('close')">{{ mt('ch.go_uplinks') }}</a>
            </div>
            <div v-else-if="isMc(s.url) && !s.bind.startsWith('if:')" class="warn-t ch-src-tip">{{ mt('ch.mc_pick_uplink') }}</div>
          </div>
        </div>
        <div><button type="button" class="btn sm ghost" :disabled="f.sources.length >= 8" @click="f.sources.push({ url: '', bind: '' })"><Icon name="plus" :size="14" />{{ mt('ch.add_backup') }}</button></div>
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.source_hint') }}</span></div>
        </template>
      </DrawerSection>

      <!-- 回放（用户 2026-12-09 定）：不回放 / 网关录制（要有数据盘，或允许了系统盘）/ 运营商回看（地址模板） -->
      <DrawerSection :title="mt('rp.title')">
        <Seg v-model="f.replay" :options="replayModes" />
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ replayHint }}</span></div>
        <Note v-if="f.replay === 'record' && f.direct" kind="bad">{{ mt('rp.direct_no_record') }}</Note>
        <Note v-else-if="f.replay === 'record' && rpLoaded && !rp.on" kind="warn">
          {{ mt('rp.no_disk') }} <a href="#/m/iptv/replay" @click="emit('close')">{{ mt('rp.go_settings') }}</a>
        </Note>
        <div v-if="f.replay === 'operator'" class="subbox form">
          <div class="fld" :class="{ 'has-err': tplErr }">
            <label for="ch-rp-url">{{ mt('rp.url') }}</label>
            <input id="ch-rp-url" v-model.trim="f.replay_url" class="inp mono" :placeholder="mt('rp.url_ph')" />
            <div v-if="tplErr" class="err-t">{{ tplErr }}</div>
            <div class="hint">{{ mt('rp.url_hint', { list: phList, first: '{url}' }) }}</div>
            <!-- 例子地址很长（运营商 token 不能断行）：放只读输入框里，不把抽屉撑宽 -->
            <template v-if="tplExample">
              <div class="hint">{{ mt('rp.example') }}</div>
              <div class="inl"><input id="ch-rp-example" class="inp mono" :value="tplExample" readonly :aria-label="mt('rp.example')" /><CopyButton :text="tplExample" /></div>
            </template>
          </div>
          <div class="fld">
            <label for="ch-rp-days">{{ mt('rp.days') }}</label>
            <label class="unit-inp"><input id="ch-rp-days" v-model.number="f.replay_days" type="number" min="1" max="30" class="inp num" placeholder="3" /><em>{{ mt('unit.day') }}</em></label>
            <div class="hint">{{ mt('rp.days_hint', { min: 1, max: 30 }) }}</div>
          </div>
        </div>
      </DrawerSection>

      <!-- 直连频道网关不拉流：处理方式、运行方式、输出、播放地址都用不上，不显示 -->
      <template v-if="!f.direct">
      <DrawerSection :title="mt('tab.process')">
        <Seg v-model="mode" :options="modes" />
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.mode_hint_' + mode) }}</span></div>
        <Note v-if="!info.ffmpeg.available" kind="warn">{{ mt('ff.none') }}</Note>
        <div v-else-if="!info.ffmpeg.x264" class="hint">{{ mt('ff.no_x264') }} <a href="#/m/iptv/settings" @click="emit('close')">{{ mt('ff.go_install') }}</a></div>
        <div v-if="mode !== 'fast'" class="subbox form">
          <div class="row2">
            <div v-if="mode === 'soft'" class="fld">
              <label for="ch-preset">{{ mt('ch.preset') }}</label>
              <select id="ch-preset" v-model="f.preset" class="sel">
                <option v-for="p in presets" :key="p.name" :value="p.name">{{ presetText(p) }}</option>
              </select>
            </div>
            <div class="fld">
              <label for="ch-audio">{{ mt('ch.audio') }}</label>
              <select id="ch-audio" v-model="f.audio" class="sel">
                <option v-for="a in ['copy', 'aac', 'mp2', 'ac3']" :key="a" :value="a">{{ mt('audio.' + a) }}</option>
              </select>
            </div>
            <div class="fld">
              <label for="ch-abr">{{ mt('ch.abr') }}</label>
              <label class="unit-inp"><input id="ch-abr" v-model.number="f.abr" type="number" min="0" max="512" class="inp num" :placeholder="mt('ch.default')" /><em>kbps</em></label>
            </div>
          </div>
          <div class="hint">{{ mt('ch.ffmpeg_hint') }}</div>
        </div>
        <div class="fld swrow">
          <div><label for="ch-fix">{{ mt('ch.fix') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.fix_hint') }}</span></div></div>
          <Switch id="ch-fix" v-model="f.fix" :label="mt('ch.fix')" />
        </div>
        <div class="fld swrow">
          <div><label for="ch-avsync">{{ mt('ch.av_sync') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.av_sync_hint') }}</span></div></div>
          <Switch id="ch-avsync" v-model="f.av_sync" :disabled="mode === 'fast'" :label="mt('ch.av_sync')" />
        </div>
      </DrawerSection>

      <DrawerSection :title="mt('ch.sec_run')">
        <Seg v-model="f.run" :options="[{ value: 'always', label: mt('run.always') }, { value: 'ondemand', label: mt('run.ondemand_of', { n: info.idle_stop || 3 }) }]" />
        <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.run_hint') }}</span></div>
        <div class="fld swrow">
          <div><label for="ch-loop">{{ mt('ch.loop') }}</label><div class="hint">{{ mt('ch.loop_hint') }}</div></div>
          <Switch id="ch-loop" v-model="f.loop" :label="mt('ch.loop')" />
        </div>
        <div class="fld">
          <label for="ch-restart">{{ mt('ch.restart_at') }}</label>
          <input id="ch-restart" v-model.trim="restartAt" class="inp mono" placeholder="04:30, 12:00" />
          <div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.restart_at_hint') }}</span></div>
        </div>
        <div class="fld swrow">
          <div><label for="ch-follow">{{ mt('ch.follow') }}</label><div class="help"><Icon name="info-circle" :size="13" /><span>{{ mt('ch.follow_hint') }}</span></div></div>
          <Switch id="ch-follow" v-model="f.follow" :label="mt('ch.follow')" />
        </div>
        <div v-if="f.follow" class="subbox form">
          <div class="row2">
            <div class="fld">
              <label for="ch-maxred">{{ mt('ch.max_redirects') }}</label>
              <input id="ch-maxred" v-model.number="f.max_redirects" type="number" min="0" max="10" class="inp num" :placeholder="mt('ch.default') + ' 5'" />
              <div class="hint">{{ mt('ch.max_redirects_hint') }}</div>
            </div>
            <div class="fld swrow">
              <div><label for="ch-remember">{{ mt('ch.remember') }}</label><div class="hint">{{ mt('ch.remember_hint') }}</div></div>
              <Switch id="ch-remember" v-model="f.remember" :label="mt('ch.remember')" />
            </div>
          </div>
        </div>
      </DrawerSection>

      <DrawerSection :title="mt('ch.sec_output')">
        <div class="fld swrow">
          <div><label for="ch-mc">{{ mt('mc.enable') }}</label><div class="hint">{{ mt('mc.hint') }}</div></div>
          <Switch id="ch-mc" v-model="f.multicast" :label="mt('mc.enable')" />
        </div>
        <div v-if="f.multicast" class="fld">
          <label>{{ mt('mc.addr') }}</label>
          <IpInput v-model="f.mc_addr" kind="ip" :placeholder="mt('mc.addr_auto')" />
          <div v-if="!f.mc_addr && channel?.mc_addr_effective" class="hint">{{ mt('mc.addr_now', { addr: channel.mc_addr_effective }) }}</div>
        </div>
        <div class="row2">
          <div class="fld">
            <label for="ch-segs">{{ mt('set.hls_segments') }}</label>
            <input id="ch-segs" v-model.number="f.hls_segments" type="number" min="0" max="20" class="inp num" :placeholder="mt('ch.use_global')" />
          </div>
          <div class="fld">
            <label for="ch-dur">{{ mt('set.hls_duration') }}</label>
            <label class="unit-inp"><input id="ch-dur" v-model.number="f.hls_duration" type="number" min="0" max="10" class="inp num" :placeholder="mt('ch.use_global')" /><em>{{ mt('unit.sec') }}</em></label>
          </div>
        </div>
      </DrawerSection>

      <DrawerSection v-if="id" :title="mt('ch.play_url')">
        <div v-for="k in ['ts', 'hls']" :key="k" class="fld">
          <label>{{ mt('ch.url_' + k) }}</label>
          <div class="inl"><input class="inp mono" :value="urls[k]" readonly :aria-label="mt('ch.url_' + k)" /><CopyButton :text="urls[k]" /></div>
        </div>
        <div class="hint">{{ mt('ch.play_hint') }}</div>
        <template v-if="trial">
          <PreviewPlayer :key="id" :channel="channel" :port="info.port" />
          <div class="hint">{{ mt('ch.trial_saved') }}</div>
        </template>
      </DrawerSection>
      </template>
      <div ref="errEl"><Note v-if="error" kind="bad">{{ error }}</Note></div>
    </ZqForm>
    <template #footer>
      <button v-if="id" type="button" class="btn danger start" @click="emit('delete', channel)"><Icon name="trash" :size="14" />{{ t('common.delete') }}</button>
      <button v-if="!trial && !f.direct" type="button" class="btn" :disabled="!id || !channel?.enabled || channel?.direct" :title="!id ? mt('ch.trial_save_first') : !channel?.enabled ? mt('ch.trial_disabled') : ''" @click="trial = true">
        <Icon name="player-play" :size="14" />{{ mt('ch.trial') }}
      </button>
      <button v-else-if="trial" type="button" class="btn" @click="trial = false"><Icon name="x" :size="14" />{{ mt('play.stop') }}</button>
      <button v-if="id" type="button" class="btn" @click="diagOpen = true"><Icon name="stethoscope" :size="14" />{{ mt('diag.title') }}</button>
      <button type="button" class="btn ghost" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button type="button" class="btn pri" :class="{ busy }" :disabled="busy" @click="save">{{ t('common.save') }}</button>
    </template>
  </Drawer>
  <!-- 二级抽屉：诊断已保存的频道 -->
  <Drawer :open="open && diagOpen" icon="stethoscope" size="wide" :title="mt('diag.title')" :sub="f.name" @close="diagOpen = false">
    <DiagPanel :id="id" />
    <template #footer><button type="button" class="btn ghost" @click="diagOpen = false">{{ t('common.close') }}</button></template>
  </Drawer>
</template>

<script setup>
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ConfirmButton, CopyButton, Drawer, DrawerSection, Icon, IpInput, Note, Seg, Switch, ZqForm, durationText, errText, moduleApi, moduleT, t, toast } from '@zq/sdk'
import { NEW_GROUP, ensureGroup, playUrls } from '../common.js'
import DiagPanel from './DiagPanel.vue'
import LogoPicker from './LogoPicker.vue'
import PreviewPlayer from './PreviewPlayer.vue'

const props = defineProps({
  open: Boolean,
  channel: Object, // 修改的频道（null 为添加）
  info: Object, // { port, idle_stop, ffmpeg: { available, x264 } }
  net: Object, // { uplinks, wans }
  presets: Array,
  groups: Array, // 分组（按顺序）
  nextNo: Number, // 新频道默认的频道号
  videos: { type: Array, default: () => [] }, // 视频文件（GET /videos 的 items）
  fill: Object, // 添加时预先填好的项（视频文件“做成频道”：{name, sources}）
})
const emit = defineEmits(['close', 'saved', 'delete', 'videos'])
const mt = moduleT('iptv')
const api = moduleApi('iptv')

const blank = () => ({ name: '', no: '', group: '', enabled: true, sources: [{ url: '', bind: '' }], fast: true, video: 'copy', audio: 'copy',
  abr: 0, preset: '', av_sync: false, fix: true, run: 'always', loop: true, follow: true, max_redirects: 0, remember: false,
  restart_at: [], hls_segments: 0, hls_duration: 0, multicast: false, mc_addr: '', unlisted: false, direct: false,
  replay: '', replay_url: '', replay_days: 0 })
const fields = Object.keys(blank())
const f = reactive(blank())
const listed = computed({ get: () => !f.unlisted, set: (v) => { f.unlisted = !v } })
const restartAt = ref('')
const id = ref('')
const logo = ref('')
const logoSrc = ref('') // 台标来源：upload / pick / auto，空为没有
const logoLib = ref('') // 用的台标库里的标准名
const logoKey = ref('') // 手动选的（空为自动，"-" 为不用台标库）
const libOpen = ref(false)
const newGroup = ref('')
const epgId = ref('')
// 当前匹配到的节目单频道（节目单页的数据里取）
const epgMatch = ref(null)
async function loadMatch(cid) {
  epgMatch.value = null
  if (!cid) return
  try {
    const e = await api.get('/epg')
    if (id.value === cid) epgMatch.value = e.channels.find((x) => x.id === cid)?.match || null
  } catch { /* 不显示 */ }
}
let epgWas = ''
const busy = ref(false)
const error = ref('')
const nameErr = ref('')
const formEl = ref(null)
const diagOpen = ref(false)
const trial = ref(false) // 试播：播这个频道已保存的设置在网关上的输出

const uplinkDevs = computed(() => (props.net?.uplinks || []).flatMap((u) => u.subs.map((s) => s.dev || (s.vid ? `${u.port}.${s.vid}` : u.port))))
// 组播地址（udp:// 或 rtp://，224–239 开头）
const isMc = (u) => /^(udp|rtp):\/\/@?(22[4-9]|23\d)\./i.test(u || '')
// 填了组播地址、还没选线路时，只有一个组播上联接口就自动选上
watch(() => f.sources.map((x) => x.url + '|' + x.bind).join(','), () => {
  if (uplinkDevs.value.length !== 1) return
  for (const x of f.sources) if (isMc(x.url) && !x.bind) x.bind = 'if:' + uplinkDevs.value[0]
})
// 分组下拉：分组列表，加上频道当前的分组（列表刚变、还没刷新时）
const groupChoices = computed(() => (f.group && !props.groups.includes(f.group) ? [...props.groups, f.group] : props.groups))
const urls = computed(() => playUrls(id.value, props.info.port))
const initial = computed(() => (f.name || '台').slice(0, 2).toUpperCase())
const presetText = (p) => (p.width ? `${p.name}（${p.width}×${p.height}，${p.bitrate} kbps）` : `${mt('ch.preset_orig')}（${p.bitrate} kbps）`)
const logoUrl = (cid) => `/api/m/iptv/channels/${cid}/logo?v=${Date.now()}`
// 处理方式三选一：极速转发 / 封装转换（ffmpeg，视频直接复制）/ 软件转码
const modes = computed(() => [
  { value: 'fast', label: mt('ch.fast') },
  { value: 'remux', label: mt('ch.remux'), disabled: !props.info.ffmpeg.available },
  { value: 'soft', label: mt('video.soft'), disabled: !props.info.ffmpeg.available || !props.info.ffmpeg.x264 },
  { value: 'hard', label: `${mt('video.hard')}（${mt('ch.later')}）`, disabled: true }, // 硬件转码：后续版本
])
const mode = computed({
  get: () => (f.fast ? 'fast' : f.video === 'soft' ? 'soft' : 'remux'),
  set: (v) => {
    f.fast = v === 'fast'
    f.video = v === 'soft' ? 'soft' : 'copy'
    if (v === 'soft' && !f.preset && props.presets.length) f.preset = props.presets[0].name
    if (v === 'fast') f.av_sync = false
  },
})
// 直连地址：只能 http/https/rtsp（后端同样校验）
const directErr = computed(() => {
  if (!f.direct) return ''
  const u = f.sources[0]?.url || ''
  return !u || /^(https?|rtspt?):\/\/[^/\s]+/i.test(u) ? '' : mt('errors.direct_source')
})
watch(() => f.direct, (d) => { if (d) trial.value = false })
// 切到运营商回看时天数还是 0（原来没开回看）：填默认 3 天，和后台一致，不显示看着像错的 0
watch(() => f.replay, (m) => { if (m === 'operator' && !f.replay_days) f.replay_days = 3 })

// 回放：能不能网关录制看 GET /replay 的 on（数据盘，或允许了系统盘）
const rp = ref({})
const rpLoaded = ref(false)
let recordWas = false // 打开时已经是录制的：录不了时也保留这个选项（不逼着改掉）
async function loadReplay() {
  rpLoaded.value = false
  try { rp.value = await api.get('/replay') } catch { rp.value = {} }
  rpLoaded.value = true
}
const replayModes = computed(() => [
  { value: '', label: mt('rp.mode_off') },
  { value: 'record', label: mt('rp.mode_record'), disabled: f.direct || (rpLoaded.value && !rp.value.on && !recordWas) },
  { value: 'operator', label: mt('rp.mode_operator') },
])
const replayHint = computed(() => (f.replay === 'record' ? mt('rp.hint_record', { days: rp.value.days || 3 }) : mt('rp.hint_' + (f.replay || 'off'))))
// 回看地址模板：占位说明、格式检查（后端同样检查）、按模板拼出的例子
const PH = ['url', 'start', 'end', 'start_utc', 'end_utc', 'utc', 'utcend', 'duration']
const phList = computed(() => PH.map((k) => `{${k}} ${mt('rp.ph_' + k)}`).join('、'))
const tplErr = computed(() => {
  const v = (f.replay_url || '').trim() // 后端会去掉前后的空格
  if (f.replay !== 'operator' || !v) return ''
  // 和后端 replay.TemplateProblem 一样分开提示：长度、空格、全角花括号、开始时间、开头
  if (v.length > 1024) return mt('errors.replay_template')
  if (/\s/.test(v)) return mt('errors.replay_tpl_space')
  if (/[｛｝]/.test(v)) return mt('errors.replay_tpl_brace')
  if (!/\{(start|utc|start_utc)\}/.test(v)) return mt('errors.replay_tpl_start')
  if (!(v.startsWith('{url}') || /^(rtspt?|https?):\/\//i.test(v))) return mt('errors.replay_tpl_prefix')
  return ''
})
const stamp = (d) => new Date(d.getTime()).toISOString().replace(/[-:T]/g, '').slice(0, 14)
const tplExample = computed(() => {
  if (f.replay !== 'operator' || tplErr.value) return ''
  const src = f.sources[0]?.url || ''
  const tpl = f.replay_url || '{url}{sep}playseek={start}-{end}'
  if (tpl.includes('{url}') && !src) return ''
  // 昨天北京时间 20:00–21:00
  const bj = new Date(Date.now() + 8 * 3600e3)
  const start = new Date(Date.UTC(bj.getUTCFullYear(), bj.getUTCMonth(), bj.getUTCDate() - 1, 20 - 8))
  const end = new Date(start.getTime() + 3600e3)
  const v = { url: src, sep: src.includes('?') ? '&' : '?', start: stamp(new Date(start.getTime() + 8 * 3600e3)), end: stamp(new Date(end.getTime() + 8 * 3600e3)),
    start_utc: stamp(start), end_utc: stamp(end), utc: String(start.getTime() / 1000), utcend: String(end.getTime() / 1000), duration: '3600' }
  return tpl.replace(/\{(url|sep|start_utc|end_utc|start|end|utcend|utc|duration)\}/g, (_, k) => v[k])
})
function moveSrc(i, d) {
  const a = f.sources
  ;[a[i], a[i + d]] = [a[i + d], a[i]]
}

// 打开时按频道填好表单
// 视频文件源
const vidRow = ref(-1) // 正在选视频文件的那一行
const videoId = (u) => (/^video:\/\/([0-9a-f]{12})$/.exec(u || '') || [])[1] || ''
const videoName = (u) => props.videos.find((v) => v.id === videoId(u))?.name || ''
function pickVideo(s, id) {
  if (!id) return
  s.url = 'video://' + id
  s.bind = '' // 不走网络
  vidRow.value = -1
}
watch(() => props.open, (o) => {
  if (!o) { trial.value = false; return } // 关抽屉就停止试播
  vidRow.value = -1
  const c = props.channel
  const b = blank()
  if (c) for (const k of fields) b[k] = JSON.parse(JSON.stringify(c[k] ?? b[k]))
  else {
    b.no = props.nextNo || ''
    if (props.fill) Object.assign(b, JSON.parse(JSON.stringify(props.fill)))
  }
  if (!b.no) b.no = '' // 没有频道号时显示为空
  Object.assign(f, b)
  restartAt.value = (b.restart_at || []).join(', ')
  id.value = c?.id || ''
  logo.value = c?.logo ? logoUrl(c.id) : ''
  logoSrc.value = c?.logo_src || ''
  logoLib.value = c?.logo_lib || ''
  logoKey.value = c?.logo_key || ''
  libOpen.value = false
  epgId.value = epgWas = c?.epg_id || ''
  newGroup.value = ''
  loadMatch(c?.id)
  recordWas = c?.replay === 'record'
  loadReplay()
  error.value = ''
  nameErr.value = ''
  busy.value = false
  diagOpen.value = false
  trial.value = false
})

async function save() {
  if (!f.name) { nameErr.value = mt('errors.name_required'); return }
  if (f.group === NEW_GROUP && !newGroup.value) { showError(mt('grp.new_required')); return }
  if (formEl.value && !formEl.value.validate()) return
  if (f.direct && (!f.sources[0]?.url || directErr.value)) { showError(directErr.value || mt('errors.direct_source')); return }
  if (tplErr.value) { showError(tplErr.value); return }
  error.value = ''
  busy.value = true
  try {
    const group = f.group === NEW_GROUP ? newGroup.value : f.group
    await ensureGroup(api, group, props.groups)
    // 直连只有一个地址：备用源不用（关掉直连时原来的备用源还在表单里）
    const sources = f.direct ? [{ url: f.sources[0].url, bind: '' }] : f.sources
    const body = { ...f, sources, group, no: f.no || 0, abr: f.abr || 0, max_redirects: f.max_redirects || 0,
      hls_segments: f.hls_segments || 0, hls_duration: f.hls_duration || 0, replay_days: f.replay_days || 0,
      restart_at: restartAt.value.split(/[,，\s]+/).filter(Boolean) }
    let cid = id.value
    const isNew = !cid
    if (cid) await api.put(`/channels/${cid}`, body)
    else cid = (await api.post('/channels', body)).id
    if (epgId.value !== epgWas) await api.put(`/channels/${cid}/epg`, { epg_id: epgId.value }) // 节目单匹配单独保存
    emit('saved')
    if (isNew) { // 新建的频道：抽屉不关，切换成修改，可以接着上传台标、试播
      id.value = cid
      epgWas = epgId.value
      toast(mt('ch.created_keep'))
      return
    }
    toast(mt('ch.saved'))
    emit('close')
  } catch (e) { showError(errText(e)) } finally { busy.value = false }
}
// 出错：抽屉很长，错误在最下面容易看不到。滚到能看见的位置，并弹出提示
const errEl = ref(null)
function showError(msg) {
  error.value = msg
  toast(msg, 'danger')
  nextTick(() => errEl.value?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}

// 台标：选择文件后立即上传（新频道保存后才能上传）
function uploadLogo(e) {
  const file = e.target.files[0]
  e.target.value = ''
  if (!file) return
  if (file.size > 128 * 1024) { error.value = mt('errors.bad_logo'); return }
  const reader = new FileReader()
  reader.onload = async () => {
    try {
      await api.put(`/channels/${id.value}/logo`, { data: reader.result })
      logo.value = reader.result
      logoSrc.value = 'upload'
      toast(mt('logo.saved'))
      emit('saved')
    } catch (err) { error.value = errText(err) }
  }
  reader.readAsDataURL(file)
}
// 从台标库里选了（或改回自动、不用台标库）：重新加载预览，列表刷新后来源跟着更新
function logoChanged(key) {
  logoKey.value = key
  logoSrc.value = key === '-' ? '' : key ? 'pick' : 'auto'
  logoLib.value = key && key !== '-' ? key : logoLib.value
  logo.value = key === '-' ? '' : logoUrl(id.value)
  emit('saved')
}
async function deleteLogo() {
  try {
    await api.del(`/channels/${id.value}/logo`)
    logo.value = logoUrl(id.value) // 删掉上传的：台标库里有的话换成它（图片加载失败时显示首字）
    logoSrc.value = ''
    toast(mt('logo.deleted'))
    emit('saved')
  } catch (err) { error.value = errText(err) }
}
</script>

<style scoped>
.ch-src-tip { font-size: var(--fs-12); margin-top: 4px; }
.grp-new { margin-top: 6px; }
.ch-logo img, .ch-avatar { width: 36px; height: 36px; border-radius: var(--r-md); object-fit: contain; flex: none; }
.ch-logo img { width: 72px; background: var(--text-3); } /* 台标 2:1，垫中灰底（白字台标在浅色主题下也看得清） */
.ch-avatar { display: grid; place-items: center; background: var(--surface-3); color: var(--text-2); font-weight: 600; font-size: var(--fs-12); }
.ch-file { display: none; }
.ch-src { display: flex; gap: 10px; align-items: flex-start; }
.ch-src + .ch-src { padding-top: 10px; border-top: 1px solid var(--line); }
.ch-src-k { flex: none; width: 4em; padding-top: 7px; font-size: var(--fs-12); }
.ch-src-b { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
</style>
