<template>
  <!-- 顶栏“通知”（管理员、工程师）：全部 / 未读页签带数量，逐条未读点，点开一条展开全文并标为已读；全部标为已读；查看全部；
       底部说明重要告警同时推送到哪些接收方（消息推送开着、有启用的接收方时；只有管理员能看到设置） -->
  <TopPop id="bell" icon="bell" :label="$t('logs.bell', { n: unreadAlerts })" :title="$t('ntf.title')" :count="unreadAlerts"
    :count-class="'lv-' + (unreadLevel || 'info')" pop-class="zq-nt" @open="onOpen">
    <div class="zq-tp-h">
      <b>{{ $t('ntf.title') }}</b>
      <button type="button" class="btn sm ghost" :disabled="!unreadAlerts" @click="readAll">{{ $t('ntf.read_all') }}</button>
    </div>
    <div class="zq-nt-tabs"><Seg v-model="tab" size="sm" :options="[{ value: 'all', label: $t('ntf.all'), count: total }, { value: 'unread', label: $t('ntf.unread'), count: unreadAlerts }]" @change="load" /></div>
    <div class="zq-nt-list">
      <div v-for="e in items" :key="e.id" class="zq-nt-it" :class="{ unread: !e.read, open: opened === e.id }" role="button" tabindex="0"
        :aria-expanded="opened === e.id" @click="openItem(e)" @keydown.enter.prevent="openItem(e)" @keydown.space.prevent="openItem(e)" @keydown.down.prevent="move($event, 1)" @keydown.up.prevent="move($event, -1)">
        <span class="zq-nt-ic" :class="alertTone(e)"><Icon :name="alertIcon(e)" :size="16" /></span>
        <div class="zq-nt-tx">
          <b>{{ alertType(e) }}</b>
          <span :class="{ trunc: opened !== e.id }">{{ alertDesc(e) }}</span>
          <small>{{ fullTime(e.ts) }}</small>
        </div>
        <span v-if="!e.read" class="zq-nt-dot" :aria-label="$t('logs.unread')" />
      </div>
      <Empty v-if="loaded && !items.length" small icon="bell" :title="tab === 'unread' ? $t('ntf.none_unread') : $t('ntf.none')" :sub="$t('ntf.none_sub')" />
    </div>
    <div class="zq-tp-f">
      <span class="faint zq-nt-push">{{ pushText }}</span>
      <router-link to="/logs/alert" class="zq-tp-link">{{ $t('ntf.view_all') }}</router-link>
    </div>
  </TopPop>
</template>

<script setup>
import { computed, ref } from 'vue'
import TopPop from './TopPop.vue'
import Empty from '../components/Empty.vue'
import Icon from '../components/Icon.vue'
import Seg from '../components/Seg.vue'
import { get, post } from '../api'
import { t } from '../i18n'
import { hasRole } from '../session'
import { toastError } from '../toast'
import { refreshUnread, unreadAlerts, unreadLevel } from '../alerts'
import { alertDesc, alertIcon, alertTone, alertType, shortTime } from '../alertfmt'

const LIMIT = 20
const tab = ref('all')
const items = ref([])
const total = ref(0)
const loaded = ref(false)
const opened = ref(0)
const push = ref(null)

async function load() {
  try {
    const r = await get(`/logs/alert?limit=${LIMIT}&offset=0${tab.value === 'unread' ? '&unread=1' : ''}`)
    items.value = r.items || []
    if (tab.value === 'all') total.value = r.total
    else if (!total.value) total.value = (await get('/logs/alert?limit=1&offset=0')).total
  } catch { /* 保持原值 */ }
  loaded.value = true
}
async function onOpen() {
  opened.value = 0
  refreshUnread()
  load()
  // 推送设置只有管理员能读；读一次就够
  if (push.value === null && hasRole('admin')) {
    try { push.value = await get('/system/push') } catch { push.value = {} }
  }
}

const fullTime = (ts) => { const s = shortTime(ts); return /^\d\d:\d\d$/.test(s) ? t('ntf.today', { t: s }) : s }
// 重要告警同时推送到哪些接收方：最多列出 2 个名称，多的写“等 N 个接收方”
const pushText = computed(() => {
  if (!push.value?.settings?.enabled) return ''
  const names = (push.value.receivers || []).filter((r) => r.enabled).map((r) => r.name)
  if (!names.length) return ''
  const ch = names.length > 2 ? t('ntf.push_more', { list: names.slice(0, 2).join('、'), n: names.length }) : names.join('、')
  return t('ntf.push_to', { ch })
})

async function mark(body) {
  try {
    await post('/logs/alert/read', body)
    refreshUnread()
  } catch (e) { toastError(e) }
}
// 点开：展开全文；未读的标为已读（本地先改，不等接口）
function openItem(e) {
  opened.value = opened.value === e.id ? 0 : e.id
  if (!e.read) {
    e.read = true
    mark({ ids: [e.id] })
  }
}
async function readAll() {
  await mark({ all: true })
  items.value.forEach((e) => { e.read = true })
  if (tab.value === 'unread') load()
}
function move(ev, d) {
  const list = [...ev.currentTarget.parentElement.querySelectorAll('.zq-nt-it')]
  const i = list.indexOf(ev.currentTarget)
  ;(list[i + d] || list[i]).focus()
}
</script>
