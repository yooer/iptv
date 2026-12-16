<template>
  <!-- 可拖动排序的列表（从 IPTV 的频道排序搬来，2026-12-13 进 @zq/sdk）：每行可以拖动，也可以点上移、下移（手机上用按钮）。
       用法：<MoveList v-model:items="list" :key-of="(x) => x.id" v-slot="{ item, index }">…</MoveList>，拖完发出 update:items（新数组） -->
  <div class="mv-list">
    <div v-for="(it, i) in items" :key="keyOf(it)" class="mv-it" :class="{ on: dragging === i }" draggable="true"
      @dragstart="dragging = i" @dragend="dragging = -1" @dragover.prevent="over(i)">
      <Icon name="arrows-up-down" :size="15" class="faint mv-grip" />
      <div class="mv-body"><slot :item="it" :index="i" /></div>
      <button type="button" class="icon-btn" :disabled="i === 0" :title="t('list.move_up')" :aria-label="t('list.move_up')" @click="move(i, i - 1)">
        <Icon name="chevron-up" :size="15" />
      </button>
      <button type="button" class="icon-btn" :disabled="i === items.length - 1" :title="t('list.move_down')" :aria-label="t('list.move_down')" @click="move(i, i + 1)">
        <Icon name="chevron-down" :size="15" />
      </button>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import Icon from './Icon.vue'
import { t } from '../i18n'

const props = defineProps({ items: { type: Array, required: true }, keyOf: { type: Function, default: (x) => x } })
const emit = defineEmits(['update:items'])
const dragging = ref(-1)

function move(from, to) {
  if (to < 0 || to >= props.items.length || from === to) return
  const a = [...props.items]
  const [x] = a.splice(from, 1)
  a.splice(to, 0, x)
  emit('update:items', a)
}
// 拖到别的行上方时，马上把拖动的行挪过去
function over(i) {
  if (dragging.value < 0 || dragging.value === i) return
  move(dragging.value, i)
  dragging.value = i
}
</script>

<style scoped>
.mv-list { border: 1px solid var(--line); border-radius: var(--r-md); overflow: hidden; }
.mv-it { display: flex; align-items: center; gap: 6px; padding: 6px 8px 6px 10px; background: var(--surface); }
.mv-it + .mv-it { border-top: 1px solid var(--line); }
.mv-it.on { background: var(--accent-soft); }
.mv-grip { cursor: grab; flex: none; }
.mv-body { flex: 1; min-width: 0; }
</style>
