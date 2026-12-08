import type { Subscription } from '@/lib/types'
import { api } from '@/lib/api'

export interface Workspace {
  id: string
  name: string
  wallet?: { available: string, reserved: string, balance: string, currency: string }
  subscriptions: Subscription[] | null
}
export interface WorkspaceSummary {
  currentWorkspaceId: string
  workspaces: Workspace[]
  availableByCurrency: Record<string, string>
}
export interface QueryKey { id: string, name: string, workspaceIds: string[] }
const base = '/api/me/workspaces'

export const workspaceApi = {
  summary: () => api.get<WorkspaceSummary>(base),
  switchTo: (workspaceId: string) => api.post<void>(base + '/switch', { workspaceId }),
  rename: (name: string) => api.put<void>(base + '/name', { name }),
  keys: () => api.get<{ items: QueryKey[] }>(base + '/query-keys'),
  issue: (name: string, workspaceIds: string[]) => api.post<{ token: string }>(base + '/query-keys', { name, workspaceIds }),
  revoke: (id: string) => api.delete(base + '/query-keys/' + id),
  link: (source: string, target: string) => api.post<{ url: string }>('/api/auth/link/start', { source, target }),
  pending: () => api.get<{ provider: string, account: string }>('/api/auth/link/pending'),
  cancel: () => api.delete('/api/auth/link/pending'),
  confirm: () => api.post<void>('/api/auth/link/confirm'),
}
