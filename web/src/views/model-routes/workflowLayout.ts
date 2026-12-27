import type { Workflow } from '@/lib/modelWorkflow'
import { outputs } from '@/lib/modelWorkflow'

export const nodeWidth = 212
export const headerHeight = 68
export const portHeight = 31
const columnGap = 80
const rowGap = 22
const padding = 26

// Recompute a layered layout after each connection. Shared children are placed
// to the right of the deepest parent and detached nodes remain editable.
export function workflowLayout(g: Workflow) {
  const depths = new Map<string, number>([[g.entry, 0]])
  for (let i = 0; i < g.nodes.length; i++) {
    let changed = false
    for (const n of g.nodes) {
      const depth = depths.get(n.id)
      if (depth === undefined || depth >= g.nodes.length) continue
      for (const b of outputs(n)) {
        if (!b.to || (depths.get(b.to) ?? -1) > depth) continue
        depths.set(b.to, depth + 1)
        changed = true
      }
    }
    if (!changed) break
  }
  const last = Math.max(0, ...depths.values())
  const heights = new Map<number, number>()
  const items = g.nodes.map(n => {
    const depth = depths.get(n.id) ?? 0
    const ports = outputs(n)
    const h = headerHeight + ports.length * portHeight + (ports.length ? 6 : 0)
    const y = heights.get(depth) ?? 0
    heights.set(depth, y + h + rowGap)
    return { n, ports, x: padding + depth * (nodeWidth + columnGap), y, depth, h, detached: !depths.has(n.id) }
  })
  const total = Math.max(0, ...heights.values())
  for (const item of items) item.y += padding + (total - (heights.get(item.depth) ?? 0)) / 2
  const lines = items.flatMap(src => src.ports.flatMap((branch, index) => {
    const dest = items.find(i => i.n.id === branch.to)
    if (!dest) return []
    const x = src.x + nodeWidth
    const y = src.y + headerHeight + portHeight * (index + 0.5)
    const end = dest.y + headerHeight / 2
    const dx = Math.max(36, (dest.x - x) * 0.5)
    const d = dest.depth - src.depth > 1
      ? `M${x} ${y} C${x + 52} ${y},${x + 12} 10,${x + 76} 10 H${dest.x - 76} C${dest.x - 12} 10,${dest.x - 52} ${end},${dest.x} ${end}`
      : `M${x} ${y} C${x + dx} ${y},${dest.x - dx} ${end},${dest.x} ${end}`
    return [{ from: src.n.id, to: dest.n.id, index, d, fallback: index === src.ports.length - 1 }]
  }))
  return { items, lines, width: padding * 2 + nodeWidth + last * (nodeWidth + columnGap), height: total - rowGap + padding * 2 }
}
