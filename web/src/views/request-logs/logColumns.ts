import type { RequestLog } from '@/lib/types'
import { cacheHitRate } from '@/lib/stats'
import { formatPercent } from '@/lib/format'

interface Column {
  id: string
  label: string
  admin?: boolean
  hidden?: boolean
  numeric?: boolean
  hint?: string
}

export const columns = [
  { id: 'time', label: '时间' },
  { id: 'user', label: '用户', admin: true },
  { id: 'client', label: '客户端', hidden: true },
  { id: 'model', label: '模型' },
  { id: 'channel', label: '渠道' },
  { id: 'entryNode', label: '入口节点', hidden: true },
  { id: 'executionNode', label: '执行节点', hidden: true },
  { id: 'protocol', label: '协议', hidden: true },
  { id: 'stream', label: '流式', hidden: true },
  { id: 'status', label: '状态' },
  { id: 'error', label: '错误类型', hidden: true },
  { id: 'ttft', label: 'TTFT', numeric: true, hint: '首字节耗时' },
  { id: 'duration', label: '耗时', numeric: true },
  { id: 'tokens', label: 'Tokens 入 / 出', numeric: true },
  { id: 'cache', label: '缓存命中率', numeric: true, hint: '缓存读 ÷ 总输入（含缓存读写）' },
  { id: 'tps', label: 'TPS', numeric: true, hint: '流式输出 Token ÷ 首字节后耗时（秒），非流式按总耗时估算' },
  { id: 'charge', label: '费用', numeric: true, hint: '钱包扣费或套餐用量' },
  { id: 'cost', label: '成本', numeric: true, admin: true, hidden: true },
] as const satisfies readonly Column[]

export type ColumnId = typeof columns[number]['id']

export function availableColumns(admin: boolean): (Column & { id: ColumnId })[] {
  return columns.filter(c => admin || !('admin' in c && c.admin))
}

export function visibleColumns(admin: boolean, preference: unknown) {
  const permitted = availableColumns(admin)
  const selected = permitted.filter(c => Array.isArray(preference) && preference.includes(c.id))
  return selected.length ? selected : permitted.filter(c => !c.hidden)
}

type Usage = Pick<RequestLog['usage'], 'input' | 'cacheRead' | 'cacheWrite' | 'estimated' | 'output'>

export function inputTokens(u: Usage) {
  return u.input + u.cacheRead + u.cacheWrite
}

export function cacheLabel(u: Usage) {
  return u.estimated ? '—' : formatPercent(cacheHitRate({ inputTokens: inputTokens(u), cacheReadTokens: u.cacheRead }))
}

export function tpsLabel(l: Pick<RequestLog, 'stream' | 'ttftMs' | 'durationMs'> & { usage: Usage }) {
  if (l.usage.estimated || !l.usage.output || (l.stream && (l.ttftMs == null || l.ttftMs < 0)))
    return '—'
  const ms = l.durationMs - (l.stream ? l.ttftMs! : 0)
  return ms > 0 ? (l.stream ? '' : '≈') + (l.usage.output * 1000 / ms).toFixed(1) : '—'
}
