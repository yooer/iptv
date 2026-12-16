<template>
  <!-- 可拖动排序的列表：每行可以拖动，也可以点上移、下移（手机上用按钮） -->
  <div class="mv-list">
    <div v-for="(it, i) in items" :key="keyOf(it)" class="mv-it" :class="{ on: dragging === i }" draggable="true"
      @dragstart="dragging = i" @dragend="dragging = -1" @dragover.prevent="over(i)">
      <Icon name="arrows-up-down" :size="15" class="faint mv-grip" />
      <div class="mv-body"><slot :item="it" :index="i" /></div>
      <button type="button" class="icon-btn" :disabled="i === 0" :title="mt('order.up')" :aria-label="mt('order.up')" @click="move(i, i - 1)">
        <Icon name="chevron-up" :size="15" />
      </button>
      <button type="button" class="icon-btn" :disabled="i === items.length - 1" :title="mt('order.down')" :aria-label="mt('order.down')" @click="move(i, i + 1)">
        <Icon name="chevron-down" :size="15" />
      </button>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import { Icon, moduleT } from '@zq/sdk'

const props = defineProps({ items: Array, keyOf: { type: Function, default: (x) => x } })
const emit = defineEmits(['update:items'])
const mt = moduleT('iptv')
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
