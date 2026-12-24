import type { Paginated } from './types'
import { api } from './api'

export interface ControlRule {
  id: string
  name: string
  enabled: boolean
  channelIds: string[]
  models: string[]
  action: 'audit' | 'block' | 'notify' | 'ban' | 'review_ban'
  notifyAdmins: boolean
  notifyUser: boolean
  windowSeconds?: number
  windowHits?: number
  reviewModels?: string[]
  reviewThreshold?: number
}
export interface ControlVerdict {
  insufficientEvidence?: boolean
  violation: boolean
  category: 'cyber' | 'distillation' | 'jailbreak' | 'none'
  confidence: number
  reason: string
}
export interface ControlEscalation {
  stage: 'counting' | 'reviewed' | 'error' | 'skipped'
  newHits?: number
  evidenceCount?: number
  duplicates?: number
  hits: number
  required: number
  windowSeconds: number
  model?: string
  verdict?: ControlVerdict
  threshold?: number
  banned: boolean
  error?: string
}
export interface ControlEscalationTest {
  jev: { reason: string, probability: number | null, scores: { label: string, probability: number }[] | null, error?: string }[]
  jevHits: number
  evidence: string
  system: string
  threshold: number
  model: string
  raw: string
  verdict?: ControlVerdict
  wouldBan?: boolean
  error?: string
}
export const controlVerdictLabels: Record<ControlVerdict['category'], string> = { cyber: '网络攻击', distillation: '模型蒸馏', jailbreak: '越狱', none: '无' }
export type ProviderKind = 'jev' | 'local' | 'openai' | 'llm'
export interface ControlProvider {
  incremental?: boolean
  localGate?: boolean
  kind: ProviderKind
  shadow: boolean
  labels: string[]
  model?: string
  threshold: number
  fallback?: boolean
  perThousand?: number
}
export interface ProviderResult {
  incremental?: boolean
  fixedCached?: boolean
  reused?: number
  calls?: number
  tokens?: number
  estimated?: boolean
  pair?: string
  skipped?: boolean
  kind: ProviderKind
  model?: string
  shadow: boolean
  hit?: string
  failure?: string
  cached?: boolean
  fallback?: boolean
  threshold: number
  cost: number
  millis: number
  scores?: { label: string, probability: number }[]
}
export interface ControlCheck {
  truncated?: boolean
  requestId: string
  version: number
  createdAt: string
  results: ProviderResult[]
}
export interface ControlSettings {
  providers?: ControlProvider[]
  localRules?: string[]
  cacheSeconds?: number
  openAIKeySet?: boolean
  enabled: boolean
  baseUrl: string
  model: string
  threshold: number
  categories: string[]
  failClosed: boolean
  reviewChars: number
  storeResponse: boolean
  storeExcerpt: boolean
  excerptChars: number
  storeSnapshots: boolean
  snapshotWindowSeconds: number
  keep: number
  minChars: number
  timeoutMs: number
  rules: ControlRule[]
  reviewPrompt: string
  version: number
  apiKeySet: boolean
  defaultReviewPrompt: string
}
export interface ControlEvent {
  id: string
  requestId: string
  ruleId: string
  userId: string
  userName: string
  keyId: string
  keyName: string
  channelId: string
  channelName: string
  model: string
  dialect: string
  reason: string
  probability: number | null
  snapshotId: string | null
  threshold: number
  reviewProbability: number | null
  reviewThreshold: number | null
  reviewedAt: string | null
  effectiveHit: boolean
  scores: { label: string, probability: number }[] | null
  excerpt: string
  failure: boolean
  action: ControlRule['action']
  actionError: string
  actionState: 'pending' | 'completed' | 'failed'
  escalationStage: '' | ControlEscalation['stage']
  escalation: ControlEscalation | null
  createdAt: string
}
export interface ControlEvidence {
  windowSeconds: number
  flaggedRequests: number
  requests: {
    eventId: string
    requestId: string
    time: string
    model: string
    jevCategory: string
    jevProbability: number | null
    excerpt: string
    duplicateOf?: string
    sameUserTurnAs?: string
    instructionExcerpt?: string
    sameInstructionAs?: string
    toolContinuation?: boolean
    truncated?: boolean
    legacyExcerpt?: boolean
    platformReply?: string
  }[]
}
export interface ControlSnapshot {
  legacyShared?: boolean
  id: string
  requestId: string
  model: string
  dialect: string
  payload: unknown
  truncated: boolean
  createdAt: string
}
export interface ControlReview {
  model: string
  result: string
  sourceRequestId: string
  probability: number | null
  threshold: number
  effectiveHit: boolean | null
  applyToken: string
}
export function controlPercent(value: number | null) { return value === null ? '—' : `${(value * 100).toFixed(1)}%` }
export const controlApi = {
  settings: () => api.get<ControlSettings>('/api/admin/control/settings'),
  checks: () => api.get<{ items: ControlCheck[] }>('/api/admin/control/checks'),
  replay: (eventId: string, batchId: string) => api.post<ControlCheck>('/api/admin/control/replay', { eventId, batchId }),
  save: (body: Omit<ControlSettings, 'apiKeySet' | 'defaultReviewPrompt' | 'openAIKeySet'> & { apiKey?: string, openAIKey?: string }) => api.put<ControlSettings>('/api/admin/control/settings', body),
  events: (params: { eventId?: string, page: number, pageSize: number, userId?: string, channelId?: string, ruleId?: string, model?: string, requestId?: string }) => api.get<Paginated<ControlEvent>>('/api/admin/control/events', { query: { ...params } }),
  remove: (id: string) => api.delete(`/api/admin/control/events/${encodeURIComponent(id)}`),
  clear: () => api.delete('/api/admin/control/events'),
  evidence: (id: string) => api.get<ControlEvidence>(`/api/admin/control/events/${encodeURIComponent(id)}/evidence`),
  snapshot: (id: string) => api.get<ControlSnapshot>(`/api/admin/control/events/${encodeURIComponent(id)}/snapshot`),
  reviewModels: () => api.get<{ models: string[] }>('/api/admin/control/review-models'),
  testEscalation: (body: { models: string[], prompt: string, samples: string[], runJev: boolean, threshold: number }) => api.post<ControlEscalationTest>('/api/admin/control/escalation/test', body),
  review: (eventId: string, model: string) => api.post<ControlReview>('/api/admin/control/review', { eventId, model }),
  applyReview: (id: string, token: string, threshold?: number) => api.post<Pick<ControlEvent, 'reviewProbability' | 'reviewThreshold' | 'effectiveHit' | 'reviewedAt'>>(`/api/admin/control/events/${encodeURIComponent(id)}/apply-review`, { token, threshold }),
}
export function controlLines(value: string): string[] { return value.split('\n').map(s => s.trim()).filter(Boolean) }

export const controlActions: Record<ControlRule['action'], string> = { audit: '仅审计', block: '拦截请求', notify: '通知用户', ban: '自动封禁账号', review_ban: '累计复审封禁' }
