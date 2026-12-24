// Human-readable plugin permissions. Keys use the server's flattened form
// (server/internal/plugin/manifest.go Permissions.flatten), which is also what
// `permissionDiff.added/removed` contain: network:<host>, secret:<name>,
// schedule:<capability>, storage:<n>keys/<n>B, dangerous:<name>. Routes of the
// manifest are listed the same way: route:<method> <path> → <upstream path>.
import type { PermissionDiff, PluginPermissions, PluginRoute } from './types'
import { CAPABILITY_LABELS, EXTENDS_LABELS } from './labels'

export type PermissionCategory = 'route' | 'network' | 'secret' | 'schedule' | 'storage' | 'dangerous' | 'other'

export interface PermissionItem {
  /** Flattened key, e.g. `network:$baseUrl`. */
  key: string
  category: PermissionCategory
  /** Short human description. */
  label: string
  /** Extra explanation (optional). */
  detail?: string
  /** Something the reviewer should weigh before approving. */
  warning?: string
}

export const PERMISSION_CATEGORY_LABELS: Record<PermissionCategory, string> = {
  route: '网关路由',
  network: '网络访问',
  secret: '密钥',
  schedule: '定时执行',
  storage: '存储',
  dangerous: '危险权限',
  other: '其他',
}

/** Flattens permissions exactly like the server (sorted). */
export function flattenPermissions(p: PluginPermissions | null | undefined): string[] {
  if (!p)
    return []
  const out: string[] = []
  for (const h of p.network ?? []) out.push(`network:${h}`)
  for (const s of p.secrets ?? []) out.push(`secret:${s}`)
  for (const s of p.schedule ?? []) out.push(`schedule:${s}`)
  if (p.storage)
    out.push(`storage:${p.storage.maxKeys}keys/${p.storage.maxBytes}B${p.storage.mode ? `/${p.storage.mode}` : ''}`)
  for (const d of p.dangerous ?? []) out.push(`dangerous:${d}`)
  return out.sort()
}

export function formatBytes(n: number): string {
  if (n < 1024)
    return `${n} B`
  if (n < 1024 * 1024)
    return `${Number.isInteger(n / 1024) ? n / 1024 : (n / 1024).toFixed(1)} KiB`
  return `${Number.isInteger(n / 1048576) ? n / 1048576 : (n / 1048576).toFixed(1)} MiB`
}

function capabilityName(name: string): string {
  const label = CAPABILITY_LABELS[name]
  return label ? `${label}（${name}）` : name
}

/** Describes one flattened permission key. */
export function describePermission(key: string): PermissionItem {
  const i = key.indexOf(':')
  const kind = i < 0 ? key : key.slice(0, i)
  const value = i < 0 ? '' : key.slice(i + 1)
  switch (kind) {
    case 'network':
      if (value === '$baseUrl')
        return { key, category: 'network', label: '渠道 Base URL 所在主机', detail: '随渠道配置变化：插件只能访问该渠道 Base URL 的主机。' }
      if (value.startsWith('*.'))
        return { key, category: 'network', label: `${value.slice(2)} 的所有子域名`, detail: `匹配 ${value}` }
      return { key, category: 'network', label: value }
    case 'secret':
      if (value === 'apiKey')
        return { key, category: 'secret', label: '渠道主 API Key', detail: '仅以不透明句柄形式提供，由宿主在发送请求时替换，插件代码无法读取明文。' }
      return { key, category: 'secret', label: `插件密钥「${value}」`, detail: '仅以不透明句柄形式提供，插件代码无法读取明文。' }
    case 'schedule':
      return { key, category: 'schedule', label: capabilityName(value), detail: '宿主按 manifest 声明的最小间隔在后台定时执行。' }
    case 'storage': {
      const m = /^(\d+)keys\/(\d+)B(\/memory)?$/.exec(value)
      if (m)
        return { key, category: 'storage', label: `最多 ${m[1]} 个键，共 ${formatBytes(Number(m[2]))}`, detail: `按（插件，渠道）隔离的键值存储。${m[3] ? '内存模式：约每秒写回数据库，异常退出可能丢失最近 1 秒的写入。' : ''}` }
      return { key, category: 'storage', label: value }
    }
    case 'route':
      return { key, category: 'route', label: value }
    case 'dangerous':
      return { key, category: 'dangerous', label: value }
    default:
      return { key, category: 'other', label: key }
  }
}

export function describePermissions(p: PluginPermissions | null | undefined): PermissionItem[] {
  return flattenPermissions(p).map(describePermission)
}

/** Key of a route in the permission diff (server/internal/plugin/routes.go item()). */
export function routeKey(r: PluginRoute): string {
  if (r.base === 'raw')
    return `route:${r.method} ${r.path} → ${r.upstreamPath}${r.handler ? ` (${r.handler.name}: ${r.handler.on.join(', ')})` : ''}`
  return `route:${r.base}${r.upstreamPath ? ` → ${r.upstreamPath}` : ''}${r.auth ? ` (${r.auth})` : ''}`
}

const STAGE_LABELS: Record<string, string> = { request: '请求', response: '响应', event: '流式事件' }

export const USAGE_LABELS: Record<string, string> = {
  input: '输入',
  inputTotal: '输入（含缓存）',
  output: '输出',
  cacheRead: '缓存读取',
  cacheWrite: '缓存写入',
  images: '图片数',
  audioSeconds: '音频秒数',
  characters: '字符数',
}

/** Describes what a route does: billing, moderation, task ownership and retries. */
export function describeRoute(r: PluginRoute): PermissionItem {
  const key = routeKey(r)
  if (r.base !== 'raw') {
    const name = EXTENDS_LABELS[r.base] ?? r.base
    return { key, category: 'route', label: `原生支持 ${name}`, detail: '该协议的请求直接发给上游，不经过协议转换。' }
  }
  const parts: string[] = []
  if (r.task?.lookup) {
    parts.push(`查询「${r.task.kind}」任务，只有创建者能访问，不计费`)
  }
  else {
    if (r.usage === 'perRequest')
      parts.push('按次计费')
    else if (r.usage)
      parts.push(`按量计费：${Object.entries(r.usage).map(([k, v]) => `${USAGE_LABELS[k] ?? k} ${[v].flat().join(' + ')}`).join('、')}`)
    if (r.text?.length)
      parts.push(`审核文本：${r.text.join('、')}`)
    if (r.task?.create)
      parts.push(`创建「${r.task.kind}」任务，创建成功即计费`)
    if (r.retry === 'always')
      parts.push('上游可能已处理的请求也会换渠道重试')
  }
  if (r.handler)
    parts.push(`插件代码 routes.${r.handler.name} 改写${r.handler.on.map(s => STAGE_LABELS[s] ?? s).join('、')}`)
  if (r.auth === 'none')
    parts.push('上游鉴权由插件代码提供')
  if (r.query?.length)
    parts.push(`转发查询参数：${r.query.join('、')}`)
  if (r.forwardHeaders?.length)
    parts.push(`转发请求头：${r.forwardHeaders.join('、')}`)
  return {
    key,
    category: 'route',
    label: `${r.method} ${r.path}`,
    detail: parts.length ? `${parts.join('；')}。` : undefined,
    warning: r.method === 'POST' && !r.task?.lookup && !r.text?.length
      ? '没有声明用户文本的位置，请求管控无法审核；启用管控的模型会拒绝这个地址的请求。'
      : undefined,
  }
}

export type DiffStatus = 'added' | 'removed' | 'unchanged'

export interface PermissionDiffItem extends PermissionItem {
  status: DiffStatus
}

/**
 * Merges the current permission list with the server's diff (relative to the
 * last approved version): every current permission is `added` or `unchanged`,
 * plus `removed` entries for permissions that were dropped.
 */
export function permissionDiffItems(current: PluginPermissions | null | undefined, diff: PermissionDiff | null | undefined, routes?: PluginRoute[] | null): PermissionDiffItem[] {
  const added = new Set(diff?.added ?? [])
  const items: PermissionDiffItem[] = [...(routes ?? []).map(describeRoute), ...describePermissions(current)]
    .map(x => ({ ...x, status: added.has(x.key) ? 'added' : 'unchanged' }))
  for (const k of diff?.removed ?? [])
    items.push({ ...describePermission(k), status: 'removed' })
  return items
}

/** Groups items by category in a fixed order. */
export function groupPermissions<T extends PermissionItem>(items: T[]): Array<{ category: PermissionCategory, label: string, items: T[] }> {
  const order: PermissionCategory[] = ['route', 'network', 'secret', 'schedule', 'storage', 'dangerous', 'other']
  return order
    .map(category => ({ category, label: PERMISSION_CATEGORY_LABELS[category], items: items.filter(x => x.category === category) }))
    .filter(g => g.items.length > 0)
}
