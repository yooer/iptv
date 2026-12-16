// 选项列表的统一写法：字符串数组，或 [{ value, label, count, icon, disabled }]
export function normOptions(list) {
  return (list || []).map((o) => (o && typeof o === 'object' ? { ...o, label: o.label ?? String(o.value) } : { value: o, label: String(o) }))
}
