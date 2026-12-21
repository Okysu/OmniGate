import { api } from './api'

export const appealFields = [
  { key: 'purpose', label: '使用目的', hint: '例如维护公司内部工具', min: 2, max: 160 },
  { key: 'client', label: '使用的客户端或应用', hint: '例如 Claude Code、自己的脚本', min: 1, max: 100 },
  { key: 'context', label: '请求背景', hint: '触发封禁时在做什么？请说明请求和上下文，至少 10 字。', min: 10, max: 1200 },
  { key: 'explanation', label: '申诉理由', hint: '为什么认为判定有误？请提供可核实的事实，至少 10 字。', min: 10, max: 1200 },
  { key: 'authorization', label: '授权与数据来源', hint: '如涉及测试或数据处理，请说明授权范围。', min: 0, max: 600 },
  { key: 'remediation', label: '补充说明', hint: '例如已采取的纠正措施或相关请求 ID。', min: 0, max: 600 },
] as const
export type AppealForm = Record<typeof appealFields[number]['key'], string> & { confirmed: boolean }
export const appealLabels = {
  available: '可申诉',
  pending: '已提交，等待复核',
  processing: '正在复核',
  manual: '等待管理员复核',
  approved: '申诉通过，请重新登录',
  rejected: '维持封禁',
  closed: '原封禁已失效，请重新登录',
}
export type AppealState = { status: keyof typeof appealLabels, caseId?: string }
type Finding = { finding: 'false_positive' | 'uncertain' | 'violation', confidence: number, reason: string, model: string }
export interface AppealRecord extends AppealState {
  id: string
  userId: string
  name: string
  eventId: string
  createdAt: string
  form: AppealForm
  report: { signals?: Finding, combined?: Finding, note?: string }
}
const endpoint = '/api/auth/appeal'
const admin = '/api/admin/control/appeals'
export const appealApi = {
  state: () => api.get<AppealState>(endpoint),
  submit: (caseId: string, form: AppealForm) => api.post<AppealState>(endpoint, { caseId, form }),
  list: (page: number) => api.get<{ items: AppealRecord[], total: number }>(`${admin}?page=${page}&pageSize=20`),
  decide: (id: string, decision: 'approved' | 'rejected') => api.post<AppealState>(`${admin}/${encodeURIComponent(id)}/decision`, { decision }),
}
