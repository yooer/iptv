<template>
  <!-- “更多”菜单（表格行末、卡片标题右侧）：按钮是三点图标加文字（默认“更多”，可用 label 换），点开下拉；
       电脑上一直显示文字，手机宽度（≤760px）只留图标（label 传了的一直显示）；
       items：[{ label, icon, action, danger, confirm, disabled, hidden, class, sep }]。
       点菜单项、点外面、按 Esc、页面滚动时关闭；上下键选择、回车执行。confirm 为文字时先弹确认框（只能按钮关闭）再执行 action。
       浮层放到 body 下按按钮位置定位（表格在横向滚动容器里也不会被裁掉）。
       inline（页面标题栏用）：电脑上（宽于 760px）各项直接显示成带文字的按钮；手机上收进带“更多”文字的按钮；
       只有一项时一直是普通按钮（决定 2026-11-22-界面按钮文字菜单四字体检云平台认证改进）。 -->
  <span class="zq-more" :class="{ inline, single: inline && acts.length === 1 }" @click.stop>
    <template v-if="inline">
      <button v-for="(it, i) in acts" :key="'i' + i" type="button" class="btn zq-more-it" :class="[it.class, { danger: it.danger }]" :disabled="it.disabled" @click="pick(it)">
        <Icon v-if="it.icon" :name="it.icon" :size="15" />{{ it.label }}
      </button>
    </template>
    <button v-if="!inline || acts.length > 1" ref="btn" type="button" :class="inline ? 'btn zq-more-btn zq-more-m' : btnClass" :title="title || $t('common.more')"
      :aria-label="title || $t('common.more')" aria-haspopup="menu" :aria-expanded="open"
      @click="toggle" @keydown.down.prevent="openAndFocus(0)"><Icon name="dots" :size="15" /><span class="t" :class="{ auto: !label && !inline }">{{ label || $t('common.more') }}</span></button>
    <Teleport to="body">
      <div v-if="open" ref="pop" class="pop zq-more-pop" :style="pos" role="menu" @click.stop @keydown="onMenuKey">
        <template v-for="(it, i) in shown" :key="i">
          <div v-if="it.sep" class="pop-sep" />
          <button v-else type="button" class="pop-it" :class="[it.class, { danger: it.danger }]" role="menuitem" :disabled="it.disabled" @click="pick(it)">
            <Icon v-if="it.icon" :name="it.icon" :size="15" />{{ it.label }}
          </button>
        </template>
      </div>
    </Teleport>
    <!-- 确认框：只能按钮关闭 -->
    <Modal :open="cf.open" :title="$t('common.please_confirm')" size="sm" @close="cf.open = false">
      <p>{{ cf.item?.confirm }}</p>
      <template #footer>
        <button type="button" class="btn ghost" @click="cf.open = false">{{ $t('common.cancel') }}</button>
        <button type="button" class="btn" :class="[cf.item?.danger ? 'dg' : 'pri', { busy: cf.busy }]" @click="runConfirmed">{{ cf.item?.label }}</button>
      </template>
    </Modal>
  </span>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref } from 'vue'
import Icon from './Icon.vue'
import Modal from './Modal.vue'
import { toastError } from '../toast'

const props = defineProps({
  items: { type: Array, default: () => [] },
  label: String, // 按钮上的文字（不传写“更多”，手机宽度只显示图标）
  inline: Boolean, // 页面标题栏：电脑上各项直接显示成按钮，手机上收进“更多”
  title: String, // 按钮的提示文字，默认“更多”
  btnClass: { type: String, default: 'btn link zq-more-btn' },
})
const open = ref(false)
const btn = ref(null)
const pop = ref(null)
const pos = reactive({ left: '0px', top: '0px' })
let openedAt = 0

// 隐藏的项去掉；分隔线不放在开头、结尾，也不连着两条
const shown = computed(() => {
  const out = []
  for (const it of props.items) {
    if (!it || it.hidden) continue
    if (it.sep && (!out.length || out[out.length - 1].sep)) continue
    out.push(it)
  }
  while (out.length && out[out.length - 1].sep) out.pop()
  return out
})

// 标题栏直接显示的按钮（不要分隔线）
const acts = computed(() => shown.value.filter((it) => !it.sep))

async function toggle() {
  if (open.value) return close()
  open.value = true
  openedAt = Date.now()
  const r = btn.value.getBoundingClientRect()
  pos.left = r.right + 'px'
  pos.top = r.bottom + 4 + 'px'
  await nextTick()
  const p = pop.value?.getBoundingClientRect()
  if (!p) return
  // 右对齐按钮；放不下时收进屏幕、下方放不下改到上方
  pos.left = Math.max(8, Math.min(r.right - p.width, innerWidth - p.width - 8)) + 'px'
  if (r.bottom + 4 + p.height > innerHeight - 8) pos.top = Math.max(8, r.top - 4 - p.height) + 'px'
  addEventListener('click', close)
  addEventListener('scroll', onScroll, true)
  addEventListener('keydown', onKey)
}
async function openAndFocus(i) {
  if (!open.value) await toggle()
  await nextTick()
  focusAt(i)
}
function close() {
  if (!open.value) return
  open.value = false
  removeEventListener('click', close)
  removeEventListener('scroll', onScroll, true)
  removeEventListener('keydown', onKey)
}
const onKey = (e) => { if (e.key === 'Escape') { close(); btn.value?.focus() } }
// 只有按钮所在的滚动区域（页面、表格）滚动时才关闭；刚打开时的滚动（滚动到按钮）不算
const onScroll = (e) => { const tg = e.target; if (Date.now() - openedAt < 300) return; if (tg === document || tg === document.scrollingElement || tg?.contains?.(btn.value)) close() }

// 键盘：上下键在可用的项之间移动，Home / End 到首尾；Tab 关闭
const items = () => [...(pop.value?.querySelectorAll('.pop-it:not(:disabled)') || [])]
function focusAt(i) {
  const list = items()
  if (!list.length) return
  list[(i + list.length) % list.length].focus()
}
function onMenuKey(e) {
  const list = items()
  const cur = list.indexOf(document.activeElement)
  if (e.key === 'ArrowDown') { e.preventDefault(); focusAt(cur + 1) }
  else if (e.key === 'ArrowUp') { e.preventDefault(); focusAt(cur < 0 ? -1 : cur - 1) }
  else if (e.key === 'Home') { e.preventDefault(); focusAt(0) }
  else if (e.key === 'End') { e.preventDefault(); focusAt(-1) }
  else if (e.key === 'Tab') close()
}

const cf = reactive({ open: false, item: null, busy: false })
async function pick(it) {
  close()
  if (it.disabled) return
  if (it.confirm) { Object.assign(cf, { open: true, item: it, busy: false }); return }
  try { await it.action?.() } catch (e) { toastError(e) }
}
async function runConfirmed() {
  cf.busy = true
  try {
    await cf.item.action?.()
    cf.open = false
  } catch (e) { toastError(e) } finally { cf.busy = false }
}
onBeforeUnmount(close)
defineExpose({ close })
</script>

<style>
/* 浮层放在 body 下：层级要高于抽屉（71）、弹窗（80），否则在抽屉、弹窗里点开会被盖住；低于悬停提示（90）、提示消息（95） */
.zq-more-pop { position: fixed; z-index: 85; min-width: 180px; }
/* 标题栏（inline）：电脑上各项是按钮（display: contents，按钮直接排进标题栏的按钮行），“更多”按钮隐藏；手机上反过来 */
.zq-more.inline { display: contents; }
.zq-more.inline > .zq-more-m { display: none; }
@media (max-width: 760px) {
  .zq-more.inline:not(.single) > .zq-more-it { display: none; }
  .zq-more.inline > .zq-more-m { display: inline-flex; }
  /* 行末、卡片里的“更多”：手机宽度只留图标 */
  .zq-more .t.auto { display: none; }
  .zq-more > .btn:has(.t.auto) { width: 28px; padding: 0; justify-content: center; }
}
</style>
