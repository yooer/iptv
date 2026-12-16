<template>
  <!-- 选房间（基座 1.0.6 进 @zq/sdk）：输入框带基座房间资料的下拉提示，也可以填房间资料里没有的房间号；
       右边“管理房间”打开基座的房间页（管理员、工程）。房间资料不在菜单里，各模块选房间的地方用这个组件当入口。
       用法：<RoomPicker v-model="form.room" />（值是房间号文字）；:with-id 时另外发出 update:roomId（选中资料里的房间时为 id，否则 0） -->
  <div class="rp-row">
    <input :id="id" class="inp mono" :value="modelValue" maxlength="16" :placeholder="placeholder || $t('rooms.number_ph')" :list="listId" autocomplete="off"
      @input="onInput($event.target.value)" />
    <datalist :id="listId">
      <option v-for="r in rooms" :key="r.id" :value="r.number">{{ label(r) }}</option>
    </datalist>
    <router-link v-if="canManage" to="/system/rooms" class="btn link" :title="$t('rooms.manage')"><Icon name="building" :size="14" /><span class="t">{{ $t('rooms.manage') }}</span></router-link>
  </div>
</template>

<script>
// 同一页多个选择框共用：编号、房间列表请求（缓存 30 秒，改了房间回来能看到）
let seq = 0
let cache = null
let cacheAt = 0
</script>

<script setup>
import { computed, onMounted, ref } from 'vue'
import Icon from './Icon.vue'
import { get } from '../api'
import { session } from '../session'

defineProps({ modelValue: { type: String, default: '' }, id: String, placeholder: String })
const emit = defineEmits(['update:modelValue', 'update:roomId'])

const listId = 'zq-rooms-' + (++seq) + '-' + Math.random().toString(36).slice(2, 7)
const canManage = computed(() => ['admin', 'engineer'].includes(session.user?.role))

// 房间列表：取不到（没有权限、基座太旧）时为空，只能手填
const rooms = ref([])
onMounted(async () => {
  if (!cache || Date.now() - cacheAt > 30000) {
    cache = get('/rooms').then((v) => v.items || []).catch(() => [])
    cacheAt = Date.now()
  }
  rooms.value = await cache
})
const label = (r) => [r.building, r.floor && r.floor + 'F', r.type].filter(Boolean).join(' · ')

function onInput(v) {
  emit('update:modelValue', v)
  const r = rooms.value.find((x) => x.number.toLowerCase() === v.trim().toLowerCase())
  emit('update:roomId', r ? r.id : 0)
}
</script>

<style scoped>
.rp-row { display: flex; align-items: center; gap: 8px; }
.rp-row > .inp { flex: 1; min-width: 0; }
</style>
