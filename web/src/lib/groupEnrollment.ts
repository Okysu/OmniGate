import { api } from './api'
import type { QuotaRule } from './types'

export interface JoinBenefits {
  name: string
  monthlyCredit: string
  plans: { name: string, duration: string, models: string[], rules: QuotaRule[] }[]
}

export interface FormField {
  key: string
  label: string
  kind: 'text' | 'textarea' | 'email' | 'digits' | 'select'
  options?: string[]
  hint?: string
  pattern?: string
  required: boolean
  unique: boolean
}
export interface GroupForm {
  enabled: boolean
  reviewerId: string | null
  reviewerIds: string[]
  fields: FormField[]
  version: number
}
export interface JoinForm {
  name: string
  member: boolean
  fields: FormField[]
  version: number
  status: string
}
export interface Application {
  submissionId: string | null
  userId: string
  name: string
  status: string
  fields: FormField[]
  answers: Record<string, string>
  validUntil: string | null
}
export const applicationStatuses: Record<string, string> = { member: '现有成员', pending: '待审核', approved: '已通过', rejected: '已驳回', revoked: '资格已结束' }
export interface PlanImpact { members: number, adopted: number, created: number, restored: number }
const path = (id: string) => `/api/groups/${encodeURIComponent(id)}`
const admin = (id: string) => `/api/admin/groups/${encodeURIComponent(id)}`
export const enrollmentApi = {
  benefits: (id: string) => api.get<JoinBenefits>(`/api/public/groups/${encodeURIComponent(id)}/join`),
  settings: (id: string) => api.get<{ form: GroupForm, plans: string[], monthlyCredit: string }>(admin(id) + '/welfare'),
  credit: (id: string, amount: string, previous: string) => api.put<{monthlyCredit: string}>(admin(id) + '/monthly-credit', {amount, previous}),
  save: (id: string, form: GroupForm) => api.put(admin(id) + '/enrollment', form),
  plan: (id: string, planId: string, enable: boolean, adopt: boolean, preview: boolean) => api.post<PlanImpact>(admin(id) + '/group-plan', { planId, enable, adopt, preview }),
  form: (id: string) => api.get<JoinForm>(path(id) + '/join'),
  apply: (id: string, answers: Record<string, string>, version: number) => api.post(path(id) + '/join', { answers, version }),
  assignments: () => api.get<{ items: { id: string, name: string }[] }>('/api/groups/review-assignments').then(r => r.items),
  queue: (id: string) => api.get<{items: Application[]}>(path(id) + '/applications').then(r => r.items),
  review: (id: string, userId: string, action: string, submissionId: string | null, validUntil?: string) => api.post(path(id) + '/applications/review', { userId, action, submissionId, validUntil }),
}
