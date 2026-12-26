// Agent tool compatibility: channel policy form and request log notes.
import type { ToolCompat, ToolPolicy } from './types'

export type ToolField = keyof ToolPolicy

export interface ToolFieldInfo {
  key: ToolField
  label: string
  description: string
  options: { value: string, label: string }[]
}

export const TOOL_FIELDS: ToolFieldInfo[] = [
  {
    key: 'mode',
    label: '工具兼容策略',
    description: '自动适配会把 Codex 等 Agent 的专有工具转换成上游支持的函数，并在响应中还原。关闭后，无法转换的内容按 API Key 的兼容模式拒绝或丢弃。',
    options: [{ value: 'auto', label: '自动适配' }, { value: 'off', label: '关闭' }],
  },
  {
    key: 'namespaces',
    label: '命名空间',
    description: '如 collaboration 下的 spawn_agent，展开为 collaboration__spawn_agent。自动：跨协议时展开，原生 Responses 直通。上游虽是 Responses 接口但不认识命名空间时，选“始终展开”。',
    options: [{ value: 'auto', label: '自动展开' }, { value: 'expand', label: '始终展开' }, { value: 'off', label: '不展开' }],
  },
  {
    key: 'customTools',
    label: '自定义工具',
    description: '如 apply_patch 这类接收自由文本的工具，转换为带 input 参数的普通函数。自动：跨协议时转换，原生 Responses 直通。',
    options: [{ value: 'auto', label: '自动转换' }, { value: 'expand', label: '始终转换' }, { value: 'off', label: '不转换' }],
  },
  {
    key: 'webSearch',
    label: '联网搜索',
    description: '跟随模型能力：同协议直通，协议不支持时按 API Key 的兼容模式处理。上游不支持搜索时，可移除搜索工具后继续请求，或直接拒绝。',
    options: [{ value: 'auto', label: '跟随模型能力' }, { value: 'drop', label: '移除后继续' }, { value: 'reject', label: '拒绝请求' }],
  },
  {
    key: 'clientMetadata',
    label: '客户端元数据',
    description: 'Codex 附带的 client_metadata（安装标识等）。自动：跨协议时过滤，原生 Responses 直通。',
    options: [{ value: 'auto', label: '自动处理' }, { value: 'drop', label: '始终过滤' }, { value: 'off', label: '不处理' }],
  },
]

/** One model override; `model` may be empty while the row is being filled in. */
export interface ToolOverrideRow {
  model: string
  policy: ToolPolicy
}

/** Copies the known fields that have a value; `auto` is kept only for overrides. */
export function toolPolicyOf(p: ToolPolicy | undefined, keepAuto = false): ToolPolicy {
  const out: Record<string, string> = {}
  for (const f of TOOL_FIELDS) {
    const v = p?.[f.key]
    if (v && (keepAuto || v !== 'auto'))
      out[f.key] = v
  }
  return out as ToolPolicy
}

export function overrideRows(t: ToolCompat | undefined): ToolOverrideRow[] {
  return Object.entries(t?.models ?? {}).map(([model, policy]) => ({ model, policy: toolPolicyOf(policy, true) }))
}

/** undefined when everything is automatic, so older backends never see the field. */
export function buildToolCompat(policy: ToolPolicy, rows: ToolOverrideRow[], models: string[]): ToolCompat | undefined {
  const out: ToolCompat = toolPolicyOf(policy)
  const overrides: Record<string, ToolPolicy> = {}
  for (const r of rows) {
    const p = toolPolicyOf(r.policy, true)
    if (models.includes(r.model) && Object.keys(p).length)
      overrides[r.model] = p
  }
  if (Object.keys(overrides).length)
    out.models = overrides
  return Object.keys(out).length ? out : undefined
}

export function toolCompatSummary(t: ToolCompat): string {
  const parts = TOOL_FIELDS
    .filter(f => t[f.key] && t[f.key] !== 'auto')
    .map(f => `${f.label}：${f.options.find(o => o.value === t[f.key])?.label ?? t[f.key]}`)
  const n = Object.keys(t.models ?? {}).length
  if (n)
    parts.push(`${n} 个模型单独设置`)
  return parts.join('；') || '自动适配'
}

// ---------- request log ----------
export type CompatKind = 'convert' | 'degrade' | 'drop'
export interface CompatNote { kind: CompatKind, text: string, code: string }

export const COMPAT_KIND_LABELS: Record<CompatKind, string> = { convert: '转换', degrade: '降级', drop: '丢弃' }
export const COMPAT_KIND_HINTS: Record<CompatKind, string> = {
  convert: '换成上游支持的形式，响应中会还原，不影响使用',
  degrade: '上游不支持原值，改用最接近的设置',
  drop: '上游不支持，未发送给上游',
}

/** Turns one warning code of the gateway into a readable note. */
export function compatNote(code: string): CompatNote {
  const note = (kind: CompatKind, text: string): CompatNote => ({ kind, text, code })
  const m = /^([^(]+)\((.*)\)$/.exec(code)
  const [name, arg] = m ? [m[1]!, m[2]!] : [code, '']
  const list = arg.split(' ').map(s => s.startsWith('+') ? `等 ${s.slice(1)} 项` : s).join('、')
  switch (name) {
    case 'tools.namespace':
      return note('convert', `展开命名空间 ${arg.split(' ').map(s => s.startsWith('+') ? `等 ${s.slice(1)} 项` : s.replace(/:(\d+)$/, '（$1 个工具）')).join('、')}`)
    case 'tools.custom':
      return note('convert', `自定义工具转为函数 ${list}`)
    case 'tools.tool_search':
      return note('convert', '工具搜索转为函数')
    case 'tools.duplicate':
      return note('drop', `重复定义的工具 ${list}，保留第一个`)
    case 'tools.web_search':
      return note('drop', '联网搜索（渠道设置为移除）')
    case 'client_metadata':
      return note('drop', '客户端元数据 client_metadata')
    case 'tool_choice':
      if (arg.startsWith('allowed_tools'))
        return note('convert', '可用工具范围改为只发送允许的工具')
  }
  const type = /^tools\[\]\.type=(.+)$/.exec(code)?.[1]
  if (type)
    return note('drop', type.startsWith('web_search') ? '联网搜索（上游协议不支持）' : `工具类型 ${type}（上游协议不支持）`)
  return note(arg.includes('->') || name === 'max_tokens' ? 'degrade' : 'drop', code)
}

/** Groups the comma-separated codes of a log entry; empty groups are omitted. */
export function compatGroups(warnings: string): { kind: CompatKind, items: CompatNote[] }[] {
  const notes = [...new Set(warnings.split(',').map(w => w.trim()).filter(Boolean))].map(compatNote)
  return (['convert', 'degrade', 'drop'] as const)
    .map(kind => ({ kind, items: notes.filter(n => n.kind === kind) }))
    .filter(g => g.items.length > 0)
}
