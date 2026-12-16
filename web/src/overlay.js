// 弹出层登记（Modal、Drawer 共用）：
// - 记录当前打开的弹窗和抽屉，后打开的在上层；
// - 按 Esc 只提示最上层（晃一下），不关闭——弹出层只能点按钮关闭；
// - 有弹出层打开时锁住背后页面的滚动；
// - 抽屉知道自己是第几层（二级抽屉显示“返回”，下层向左让出一点）。
import { computed, onBeforeUnmount, reactive, watch } from 'vue'

const stack = reactive([])
let seq = 0

function onKey(e) {
  if (e.key !== 'Escape' || !stack.length) return
  e.preventDefault()
  stack[stack.length - 1].nudge()
}

function add(item) {
  if (stack.some((x) => x.id === item.id)) return
  stack.push(item)
  if (stack.length === 1) {
    document.addEventListener('keydown', onKey)
    document.body.classList.add('zq-ov-lock')
  }
}

function remove(id) {
  const i = stack.findIndex((x) => x.id === id)
  if (i < 0) return
  stack.splice(i, 1)
  if (!stack.length) {
    document.removeEventListener('keydown', onKey)
    document.body.classList.remove('zq-ov-lock')
  }
}

// useOverlay(kind, () => 是否打开, 提示函数)：kind 为 'modal' 或 'drawer'
export function useOverlay(kind, isOpen, nudge) {
  const id = ++seq
  watch(isOpen, (v) => (v ? add({ id, kind, nudge }) : remove(id)), { immediate: true })
  onBeforeUnmount(() => remove(id))
  const index = computed(() => stack.findIndex((x) => x.id === id))
  // 在自己下面已经打开的抽屉数：0 为第一层
  const depth = computed(() => (index.value < 0 ? 0 : stack.slice(0, index.value).filter((x) => x.kind === 'drawer').length))
  // 上面还有抽屉（自己被盖住）
  const covered = computed(() => index.value >= 0 && stack.slice(index.value + 1).some((x) => x.kind === 'drawer'))
  return { depth, covered }
}
