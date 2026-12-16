// useDirty：记录表单在加载 / 保存后的内容，和当前内容比较，得出“有没有改动”。
//   const { dirty, mark, reset } = useDirty(() => form)
//   加载或保存成功后调用 mark()；“撤销”调用 reset() 把表单恢复到上次记录的内容。
import { computed, ref } from 'vue'

export function useDirty(get) {
  const saved = ref('')
  const snap = () => JSON.stringify(get())
  const dirty = computed(() => saved.value !== '' && snap() !== saved.value)
  const mark = () => { saved.value = snap() }
  // 把记录的内容写回表单（只覆盖已有的键）
  const reset = () => {
    if (!saved.value) return
    const target = get(), old = JSON.parse(saved.value)
    for (const k of Object.keys(old)) target[k] = old[k]
  }
  return { dirty, mark, reset }
}
