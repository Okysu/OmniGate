import type { CatalogPlan } from './types'
import type { AudienceFilter } from './audience'
import { emptyAudience } from './audience'
import { api } from './api'
export type CampaignConditions = AudienceFilter
export interface CampaignReward { quantity: number, kind?: '5h' | 'weekly' | 'both', validDays?: number, planIds?: string[] }
export const triggerNames = {
  newDiscount: '新购 95 折', firstRecharge: '首次余额充值', recharge: '单笔余额充值', totalRecharge: '累计余额充值',
  firstPurchase: '首次付费购买', new: '新购套餐', renew: '续费套餐', upgrade: '升级套餐',
  purchase: '付费购买（含续费、升级）', paidActive: '领取时持有付费套餐', active: '活动开始时持有套餐', continuous: '连续持有有效套餐',
}
export interface ActivityTrigger {
  includeHistory?: boolean
  kind: keyof typeof triggerNames
  amount?: string
  count?: number
  planIds?: string[]
  auto: boolean
  exclusive?: string
}
export interface CampaignRewardItem { targetName?: string, type: 'discount' | 'extend' | 'restore' | 'badge' | 'balance' | 'subscription' | 'reset_card' | 'lottery', amount?: string, planId?: string | null, quantity?: number, kind?: string, validDays?: number, planIds?: string[], plan?: CatalogPlan }
export interface Campaign {
  trigger?: ActivityTrigger
  id: string
  title: string
  description: string
  status: 'draft' | 'active' | 'archived'
  rewardType: CampaignRewardItem['type'] | 'bundle'
  reward: CampaignReward | null
  rewards: CampaignRewardItem[] | null
  planId: string | null
  amount: string
  price: string
  stock: number
  perUserLimit: number
  startsAt: string | null
  endsAt: string | null
  conditions: CampaignConditions
  version: number
}
export interface PublicCampaign extends Pick<Campaign, 'id' | 'title' | 'description' | 'rewardType' | 'reward' | 'rewards' | 'amount' | 'price' | 'stock' | 'perUserLimit' | 'startsAt' | 'endsAt'> {
  automatic?: boolean
  rechargeThreshold?: string
  includeHistory?: boolean
  triggerLabel?: string
  requirements: string[]
  minPaidInvitees?: number
  plan?: CatalogPlan
}
export function emptyReward(type: CampaignRewardItem['type'] = 'balance'): CampaignRewardItem {
  if (type === 'discount') return { type }
  if (type === 'extend' || type === 'restore') return { type, quantity: type === 'extend' ? 1 : 15, planIds: [] }
  if (type === 'badge') return { type, kind: '' }
  if (type === 'balance') return { type, amount: '1' }
  if (type === 'subscription') return { type, planId: null }
  if (type === 'lottery') return { type, quantity: 1 }
  return { type, quantity: 1, kind: 'weekly', validDays: 7, planIds: [] }
}
export function emptyCampaign(): Campaign {
  return { id: '', title: '', description: '', status: 'draft', rewardType: 'balance', reward: null, rewards: [emptyReward()], planId: null, amount: '1', price: '0', stock: -1, perUserLimit: 1, startsAt: null, endsAt: null, conditions: emptyAudience(), version: 0 }
}
export function newSparkTier(): Campaign {
  const c = emptyCampaign()
  c.title = '星火计划'
  c.conditions.minPaidInvitees = 3
  c.rewards = [{ type: 'balance', amount: '5' }]
  return c
}
export interface SparkPreview {
  version: number
  items: { id: string, name: string, paidInvitees: number, pending?: number }[]
  total: number
  stock: number
  available: boolean
}
export interface SparkResult { granted: string[], failed: Record<string, string> }
export function campaignRewards(c: Pick<Campaign, 'rewardType' | 'reward' | 'rewards' | 'amount'> & { planId?: string | null, plan?: CatalogPlan }): CampaignRewardItem[] {
  if (c.rewards?.length) return c.rewards
  if (c.rewardType === 'bundle') return []
  const type = c.rewardType
  if (type === 'balance') return [{ type, amount: c.amount }]
  if (type === 'subscription') return [{ type, planId: c.planId, plan: c.plan }]
  return [{ type, ...c.reward! }]
}
export function quotaPack(r: CampaignRewardItem) {
  if (r.type !== 'subscription' || r.plan?.rules?.length !== 1) return
  const rule = r.plan.rules[0]
  if (rule?.meter !== 'charge' || rule.window.kind !== 'lifetime') return
  const gpt = r.plan.models?.length && r.plan.models.every(m => m.startsWith('gpt-'))
  return { label: gpt ? 'GPT 额度包' : '模型额度包', amount: rule.limit, duration: r.plan.duration?.replace(/^(\d+)d$/, '$1 天') }
}
export function rewardTitle(r: CampaignRewardItem): string {
  if (r.type === 'extend') return (r.targetName ?? '指定套餐') + ' 延期 ' + r.quantity + ' 天'
  if (r.type === 'restore') return (r.targetName ?? '指定套餐') + ' · ' + r.kind + ' 回补 ' + r.quantity + '%'
  if (r.type === 'badge') return '徽章 · ' + r.kind
  if (r.type === 'balance') return '钱包余额 $' + r.amount
  if (r.type === 'discount') return '新购 95 折 · 每单最多减 4.95'
  if (r.type === 'subscription') {
    const pack = quotaPack(r)
    if (pack) return pack.label + ' $' + pack.amount + (pack.duration ? ' · ' + pack.duration : '')
    return r.plan?.name ? '套餐 · ' + r.plan.name : '套餐奖励'
  }
  if (r.type === 'lottery') return (r.quantity ?? 0) + ' 次抽奖'
  return (r.quantity ?? 0) + ' 张' + ({ weekly: '周重置卡', '5h': '5 小时重置卡', both: '双重置卡' })[r.kind as 'weekly' | '5h' | 'both']
}
/** A reward as one big figure and the words that explain it. */
export function rewardParts(c: Parameters<typeof campaignRewards>[0]): { big: string, small: string } {
  const [first, ...rest] = campaignRewards(c)
  if (!first) return { big: '', small: '' }
  const pack = quotaPack(first)
  const main = pack
    ? { big: '$' + pack.amount, small: pack.label + (pack.duration ? ' · ' + pack.duration + '有效' : '') }
    : first.type === 'balance'
      ? { big: '$' + first.amount, small: '钱包余额' }
      : first.type === 'lottery'
        ? { big: (first.quantity ?? 0) + ' 次', small: '抽奖机会' }
        : first.type === 'discount'
          ? { big: '95 折', small: '新购立减，每单最多减 4.95' }
          : first.type === 'reset_card'
            ? { big: (first.quantity ?? 0) + ' 张', small: rewardTitle(first).replace(/^\d+ 张/, '') }
            : { big: rewardTitle(first), small: '' }
  return { big: main.big, small: [main.small, ...rest.map(rewardTitle)].filter(Boolean).join(' + ') }
}
export function campaignRewardTitle(c: Parameters<typeof campaignRewards>[0]): string { return campaignRewards(c).map(rewardTitle).join(' + ') }
export function campaignState(c: PublicCampaign, now = Date.now()): string {
  if (c.startsAt && now < Date.parse(c.startsAt)) return '未开始'
  if (c.endsAt && now >= Date.parse(c.endsAt)) return '已结束'
  if (c.stock === 0) return '已领完'
  return '进行中'
}
export const benefitsApi = {
  list: () => api.get<{ items: PublicCampaign[] }>('/api/public/benefits'),
  get: (id: string) => api.get<PublicCampaign>(`/api/public/benefits/${id}`),
  claims: () => api.get<{ counts: Record<string, number>, available?: Record<string, number>, rechargeTotals?: Record<string, string>, badges?: string[] }>('/api/benefits/claims'),
  claim: (id: string, requestId: string, expectedPrice: string) => api.post(`/api/benefits/campaigns/${id}/claim`, { requestId, expectedPrice }),
  adminList: () => api.get<{ items: Campaign[] }>('/api/admin/benefits/campaigns'),
  sparkPreview: (id: string) => api.get<SparkPreview>(`/api/admin/benefits/campaigns/${id}/spark`),
  sparkBackfill: (id: string, version: number, userIds: string[]) => api.post<SparkResult>(`/api/admin/benefits/campaigns/${id}/spark`, { version, userIds }),
  save: (c: Campaign) => {
    const body = { trigger: c.trigger, title: c.title, description: c.description, status: c.status, rewards: campaignRewards(c).map(({ plan: _plan, ...reward }) => reward), price: c.price, stock: c.stock, perUserLimit: c.perUserLimit, startsAt: c.startsAt, endsAt: c.endsAt, conditions: c.conditions, version: c.version }
    return c.id ? api.put<Campaign>(`/api/admin/benefits/campaigns/${c.id}`, body) : api.post<Campaign>('/api/admin/benefits/campaigns', body)
  },
}

/** Campaign dates are configured and displayed in Beijing time (UTC+8). */
export function benefitDateInput(iso: string | null): string { return iso ? new Date(Date.parse(iso) + 8 * 3600000).toISOString().slice(0, 16) : '' }
export function benefitDateISO(value: string | null): string | null { return value ? new Date(value + '+08:00').toISOString() : null }
export function formatBenefitDate(iso: string): string { return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(iso)) }
