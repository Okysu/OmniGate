import { amountSign, isValidAmount } from './money'
import { api } from './api'

export interface Rate {
  group: string
  new: number
  renew: number
  upgrade: number
}

export interface Level {
  name: string
  threshold: number
  keep: number
  wallet: number
  draws: number
  rates: Rate[]
}

export interface Membership {
  version: number
  enabled: boolean
  started: string
  levels: Level[]
}

export interface Growth {
  id: string
  amount: string
  source: string
  at: string
  reversed: boolean
}

export interface State {
  level: number
  peak: number
  growth: string
  balance: string
  monthPaid: string
  assessment: string
  chances: number
  history: Growth[]
}

export interface Member {
  id: string
  name: string
  state: State
}

export interface Source {
  createdAt?: string
  id: string
  kind: string
  amount: string
  label: string
  count: number
  included: boolean
}

export interface Import {
  config: Membership
  batches: Record<string, string>
  manual: string[]
}
const path = '/api/admin/billing/membership'

export const membership = {
  me: () => api.get<{
    enabled: boolean
    levels: Level[]
    state: State
  }>('/api/billing/membership'),
  draw: () => api.post('/api/billing/membership/draw', {}),
  admin: () => api.get<{
    config: Membership
    sources: Source[]
    members: Member[]
  }>(path),
  preview: (data: Import) => api.post<{
    members: Member[]
  }>(path + '/preview', data),
  save: (data: Import) => api.put(path, data),
  reverse: (id: string, note: string) => api.post(path + '/reverse', { id, note }),
}

export function stage(start: string) { return !!start && !start.startsWith('0001-') }

export function date(at: string) { return new Date(at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) }

export function memberImport(config: Membership, sources: Source[], selected: Record<string, boolean>): Import {
  const rows = sources.filter(s => selected[s.id] && !s.included)
  return { config, manual: rows.filter(s => s.kind === 'manual').map(s => s.id), batches: Object.fromEntries(rows.filter(s => s.kind !== 'manual').map(s => [s.id, s.amount.trim()])) }
}

export function validateImport(payload: Import) {
  const levels = payload.config.levels
  const percent = (n: number) => Number.isInteger(n) && n > 0 && n <= 100
  for (const [index, l] of levels.entries()) {
    const prev = levels[index - 1]
    const label = 'Lv.' + index + ' '
    if (!l.name.trim())
      return label + '请填写等级名称'
    if (!Number.isInteger(l.threshold) || l.threshold < 0 || l.threshold > 10000000 || (prev && l.threshold <= prev.threshold))
      return label + '成长门槛须为递增的整数，最高 1000 万'
    if (!Number.isInteger(l.keep) || l.keep < 0 || l.keep > l.threshold || (prev && l.keep < prev.keep))
      return label + '保级金额须为整数，不低于上一级且不超过成长门槛'
    if (!percent(l.wallet) || l.rates.some(r => ![r.new, r.renew, r.upgrade].every(percent)))
      return label + '实付百分比须为 1 至 100 的整数'
    if (!Number.isInteger(l.draws) || l.draws < 0 || l.draws > 100 || (!l.keep && l.draws))
      return label + '赠抽次数须为 0 至 100 的整数，免保级时请填 0'
  }
  for (const [id, value] of Object.entries(payload.batches)) {
    if (!isValidAmount(value) || amountSign(value) <= 0)
      return '请为批次 ' + id + ' 填写大于 0 的每次实收金额'
  }
  return ''
}
