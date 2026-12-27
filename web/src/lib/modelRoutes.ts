import type { Workflow } from './modelWorkflow'
import { api } from './api'
import { automatic, workflowError, workflowStats } from './modelWorkflow'

export const modes = {
  workflow: { name: '可视化工作流', summary: '多级判断，自选执行模型', detail: '串联条件分支和 LLM 分类，按任务难度选择模型。' },
  sticky: { name: '会话锁定', summary: '首轮选模，后续沿用', detail: '适合长对话、编程助手。只在首轮判断，后续优先复用模型和缓存。' },
  upgrade: { name: '按需升级', summary: '允许升级，不主动降级', detail: '适合由浅入深的任务。命中条件后改用进阶模型，本次会话不再主动降级。首次升级可能产生冷缓存费用。' },
  dynamic: { name: '逐次判断', summary: '每次重新选择', detail: '适合独立请求。每次都按规则选择，长对话中来回切换可能增加输入费用。' },
  priority: { name: '固定优先', summary: '始终使用首选模型', detail: '适合快速任务或固定预算。可指定一个备用模型，仅在请求发出前检查可用性。' },
}
export type RouteMode = keyof typeof modes
export interface ModelRoute {
  alias: string
  description: string
  mode: RouteMode
  primary: string
  advanced: string
  thresholdKiB: number
  tools: boolean
  highReasoning: boolean
  allowAlternate: boolean
  enabled: boolean
  workflow?: Workflow
}
export interface RouteSet { version: number, routes: ModelRoute[] }
export interface RouteSettings { personal: RouteSet, platform: RouteSet, models: string[], platformModels?: string[] }
export const modelRoutesApi = {
  list: () => api.get<RouteSettings>('/api/model-routes'),
  save: (platform: boolean, data: RouteSet) => api.put<RouteSet>(platform ? '/api/admin/model-routes' : '/api/model-routes', data),
}

export function emptyRoute(): ModelRoute {
  return { alias: '', description: '', mode: 'sticky', primary: '', advanced: '', thresholdKiB: 128, tools: false, highReasoning: true, allowAlternate: false, enabled: true }
}

export function workflowRoute(workflow = automatic()): ModelRoute {
  return { ...emptyRoute(), mode: 'workflow', highReasoning: false, thresholdKiB: 0, workflow }
}

export function workflowTargets(g: Workflow) {
  return [...new Set(g.nodes.filter(n => n.kind === 'model').map(n => n.model || '待选模型'))].join(' · ')
}

// Never silently replace an unavailable preset target with an arbitrary
// (potentially more expensive) model from a user's catalog.
export function presets(models: string[]): ModelRoute[] {
  const find = (...names: string[]) => names.find(m => models.includes(m)) ?? ''
  const fast = find('deepseek-v4.1-flash', 'deepseek-flash', 'glm-5.3-flash', 'gemini-3.8-flash')
  const sol = find('gpt-6.2-sol', 'gpt-6.1-sol')
  const astra = find('gpt-6.3-astra', 'gpt-6.2-astra')
  const base = { ...emptyRoute(), primary: sol || fast, advanced: astra }
  return [
    { ...workflowRoute(automatic(fast, sol, astra)), alias: 'auto', description: '由轻量模型判断任务难度，分给快速、日常或深度推理模型。同一会话沿用首轮选择。' },
    { ...base, alias: 'fastmodel', mode: 'priority', primary: fast || sol, advanced: '', thresholdKiB: 0, highReasoning: false, description: '短问答与改写。固定使用轻量模型，默认不切换。' },
    { ...base, alias: 'code', mode: 'upgrade', tools: true, thresholdKiB: 0, description: '编程助手。声明工具或请求高推理时升级，普通追问保持原模型。' },
    { ...base, alias: 'batch', mode: 'dynamic', primary: fast, advanced: sol || astra, thresholdKiB: 64, highReasoning: false, description: '独立任务。逐次按正文大小分配，达到 64 KiB 时使用进阶模型。' },
    { ...workflowRoute(automatic(fast, sol, astra, true)), alias: 'agent', description: '高推理或大请求直接用深度模型，其余任务交给 LLM 分类。工具续跑优先沿用同一模型。' },
    { ...base, alias: 'balanced', description: '高推理或正文达到 128 KiB 时选用进阶模型。只在首轮检查本地条件。' },
  ]
}

export function routeError(r: ModelRoute, models: string[], others: ModelRoute[]): string {
  if (!/^[a-z][a-z0-9._-]{0,63}$/.test(r.alias)) return '用小写字母开头，只能含小写字母、数字、点、横线或下划线，最多 64 位。'
  if (models.includes(r.alias) || others.some(x => x.alias === r.alias)) return '名称已被占用，请换一个名称。'
  if (r.mode === 'workflow') return workflowError(r.workflow, models)
  if (!models.includes(r.primary) || ((r.mode !== 'priority' || r.allowAlternate) && !models.includes(r.advanced))) return '请从当前可用模型中选择目标。'
  if (r.primary === r.advanced) return '两个目标模型不能相同。'
  if (!Number.isInteger(r.thresholdKiB) || r.thresholdKiB < 0 || r.thresholdKiB > 65536) return '正文阈值应为 0 到 65536 之间的整数。'
  if (r.mode !== 'priority' && !r.thresholdKiB && !r.tools && !r.highReasoning) return '请选择至少一项进阶条件。'
  return ''
}

export function conditions(r: ModelRoute) {
  if (r.mode === 'workflow' && r.workflow) {
    const { calls } = workflowStats(r.workflow)
    return `${r.workflow.policy === 'sticky' ? '会话锁定' : '逐次判断'} · ${calls ? '最多 ' + calls + ' 次付费分类' : '仅本地判断'}`
  }
  if (r.mode === 'priority') return r.allowAlternate ? '首选不可用时尝试备用模型' : '仅使用首选模型'
  return [r.highReasoning && '高推理', r.tools && '声明工具', r.thresholdKiB && `正文 ≥ ${r.thresholdKiB} KiB`].filter(Boolean).join(' 或 ') || '未指定条件'
}

export interface Sample { size: number, tools: boolean, high: boolean, prior: 'none' | 'primary' | 'advanced' }

export function simulateRoute(r: ModelRoute, s: Sample) {
  if (r.mode === 'priority') return { advanced: false, reason: '固定使用首选' }
  if ((r.mode === 'sticky' && s.prior !== 'none') || (r.mode === 'upgrade' && s.prior === 'advanced'))
    return { advanced: s.prior === 'advanced', reason: '沿用本次会话' }
  if (r.highReasoning && s.high) return { advanced: true, reason: '高推理请求' }
  if (r.tools && s.tools) return { advanced: true, reason: '已声明工具' }
  if (r.thresholdKiB && s.size >= r.thresholdKiB) return { advanced: true, reason: '达到正文阈值' }
  return { advanced: false, reason: '未触发进阶条件' }
}
