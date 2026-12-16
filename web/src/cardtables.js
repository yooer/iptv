// 手机端“卡片行”：给表格的单元格写上所在列的表头（data-label），窄屏时 list.css 把每行显示成一张卡片
// （左边列名、右边内容，操作按钮不用横向滑动就能点到）。统一列表（ZqList）每次更新后自己调用 markTable；自己画的 .zl-tbl.cards 表格也可以调用。

// labels 按列返回表头文字；多行表头（rowspan / colspan）按网格展开，同一列的多层表头用“ · ”连接
function labels(table) {
  const head = table.tHead
  if (!head) return []
  const grid = []
  ;[...head.rows].forEach((tr, r) => {
    grid[r] = grid[r] || []
    let c = 0
    for (const th of tr.cells) {
      while (grid[r][c] !== undefined) c++
      for (let i = 0; i < (th.rowSpan || 1); i++) {
        for (let j = 0; j < (th.colSpan || 1); j++) {
          grid[r + i] = grid[r + i] || []
          grid[r + i][c + j] = th.textContent.trim()
        }
      }
      c += th.colSpan || 1
    }
  })
  const cols = Math.max(0, ...grid.map((r) => r.length))
  return Array.from({ length: cols }, (_, c) => [...new Set(grid.map((r) => r[c]).filter(Boolean))].join(' · '))
}

// markTable 给一个表格的单元格写上列名（统一列表 ZqList 也用它）；勾选列、操作列（zl-opc）不加列名
export function markTable(table) {
  const l = labels(table)
  if (!l.length) return false
  for (const body of table.tBodies) {
    for (const tr of body.rows) {
      let c = 0
      for (const td of tr.cells) {
        // 跨列的行（空状态、错误说明）不加列名
        const v = td.colSpan > 1 || td.classList.contains('ck') || td.classList.contains('zl-opc') ? '' : l[c] || ''
        if (td.dataset.label !== v) td.dataset.label = v
        c += td.colSpan || 1
      }
    }
  }
  return true
}
