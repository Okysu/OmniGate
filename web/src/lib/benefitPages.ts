import { api } from './api'
import type { Campaign, PublicCampaign } from './benefits'

export const kinds = {
  text: '规则正文',
  stats: '数据卡片',
  timer: '倒计时',
  campaigns: '关联活动',
  progress: '阶梯进度',
  table: '奖励表格',
  plans: '套餐卡片',
  rebates: '返利记录',
  faq: '常见问题',
  button: '跳转按钮',
}
export const audiences = {
  all: '所有人',
  guest: '未登录',
  member: '已登录',
  paid: '有付费订单',
  claimed: '已领取',
  unclaimed: '尚未领取',
  eligible: '有已达标活动',
}
export const targets = {
  '/console/store': '购买套餐',
  '/console/billing': '钱包与兑换',
  '/console/referral': '邀请好友',
  '/console/benefits': '活动中心',
  '/login': '登录',
}
export const variables = {
  'user.name': '用户名',
  'user.balance': '可用余额',
  'user.plan': '有效套餐',
  'invite.count': '有效直邀',
  'invite.reward': '累计返利',
  'campaign.recharge.total': '专题期充值',
  'campaign.recharge.remaining': '距下一充值档',
  'campaign.reward.total': '已领额度包合计',
  'activity.stock': '首个活动剩余份数',
  'activity.progress': '已领活动数',
  'page.endTime': '专题截止时间',
}
export interface Block {
  kind: keyof typeof kinds
  title: string
  text: string
  target: string
  ids: string[]
  show: keyof typeof audiences
  columns: number
  tabs: boolean
  display?: string
  icon?: string
  defaultTab?: boolean
}
export interface Topic {
  layout?: string
  badge?: string
  banner?: string
  focus?: string
  countdown?: boolean
  title: string
  summary: string
  color: string
  cover: string
  gap: number
  radius: number
  startsAt: string | null
  endsAt: string | null
  hideChildren: boolean
  blocks: Block[]
}
export interface RecordPage {
  slug: string
  version: number
  live: number
  savedAt: string
  page: Topic
}
export interface Progress {
  recharge: string
  paid: boolean
  quota: Record<string, string>
}
const admin = '/api/admin/benefits/pages'
export const pageApi = {
  list: () => api.get<{ items: RecordPage[] }>('/api/public/benefit-pages'),
  admin: () => api.get<{ items: RecordPage[] }>(admin),
  history: (slug: string) => api.get<{ items: RecordPage[] }>(admin + '/' + slug),
  save: (r: RecordPage, action: 'save' | 'publish' | 'offline') =>
    api.put<RecordPage>(admin + '/' + r.slug, { version: r.version, page: r.page, action }),
  progress: (slug: string) => api.get<Progress>('/api/benefits/pages/' + slug + '/progress'),
}
export function block(kind: Block['kind'], title: string = kinds[kind], text = ''): Block {
  return { kind, title, text, ids: [], columns: 2, show: 'all', tabs: false, target: '/console/store' }
}
export function linked(page: Topic) {
  return [...new Set(page.blocks.filter((b) => b.kind === 'campaigns').flatMap((b) => b.ids))]
}
export function template(type: 'blank' | 'spark' | 'year', campaigns: Campaign[]): RecordPage {
  const page: Topic = {
    title: '新专题',
    summary: '',
    startsAt: null,
    endsAt: null,
    cover: '',
    hideChildren: false,
    color: '#145c50',
    gap: 24,
    radius: 18,
    blocks: [],
  }
  const record = { page, slug: '', live: 0, version: 0, savedAt: '' }
  function group(title: string, items: Campaign[]) {
    const b = block('campaigns', title)
    b.ids = items.map((c) => c.id)
    page.blocks.push(b)
  }
  if (type === 'year') {
    record.slug = 'new-year-2027'
    page.title = '向新而行 · 2027'
    page.summary = '让 AI 的进步成为我们的进步。'
    page.color = '#0b2544'
    page.layout = 'featured'
    page.banner = 'winter'
    page.badge = '跨年限定'
    page.countdown = true
    page.gap = 18
    const events = campaigns
      .filter((c) => /^(圣诞补给|跨年蓄势|长明计划|初见有礼|岁末足迹)/.test(c.title) && c.status !== 'archived')
      .reverse()
    page.startsAt = events.find(c => !c.title.startsWith('岁末足迹'))?.startsAt ?? events[0]?.startsAt ?? null
    page.endsAt = events[0]?.endsAt ?? null
    for (const [name, icon] of Object.entries({
      圣诞补给: 'tree',
      跨年蓄势: 'coins',
      长明计划: 'flame',
      初见有礼: 'orbit',
      岁末足迹: 'star',
    })) {
      if (name === '岁末足迹' && !events.some(c => c.title.startsWith(name))) continue
      group(
        name,
        events.filter((c) => c.title.startsWith(name)),
      )
      const b = page.blocks[page.blocks.length - 1]!
      b.icon = icon
      b.defaultTab = icon === 'coins'
      b.display = b.defaultTab || name === '岁末足迹' ? 'tiers' : 'choices'
    }
    page.blocks.push({
      ...block(
        'stats',
        '我的跨年奖励',
        '已获额度 | ${{campaign.reward.total}}\n已领活动 | {{activity.progress}}\n累计兑换 | ¥{{campaign.recharge.total}}',
      ),
      show: 'member',
      columns: 3,
    })
    page.blocks.push(
      block(
        'faq',
        '常见问题',
        '奖励会影响原套餐吗？|额度包独立使用，不改变原套餐的刷新时间。\n如何参加？|请查看各档活动的领取条件和剩余份数。',
      ),
    )
  } else if (type === 'spark') {
    record.slug = 'spark'
    page.title = '星火计划'
    page.summary = '邀请好友，点亮下一颗星。'
    page.color = '#393575'
    const tiers = campaigns
      .filter((c) => c.conditions.minPaidInvitees && c.status !== 'archived')
      .sort((a, b) => Number(a.conditions.minPaidInvitees) - Number(b.conditions.minPaidInvitees))
    page.blocks.push(
      {
        ...block('stats', '我的邀请', '有效直邀 | {{invite.count}} 人\n累计返利 | ${{invite.reward}}'),
        show: 'member',
      },
      {
        ...block('progress', '邀请进度', tiers.map((c) => c.conditions.minPaidInvitees).join(',')),
        target: 'invite',
        show: 'member',
      },
      { ...block('button', '邀请好友'), target: '/console/referral' },
    )
    group('阶梯奖励', tiers)
    page.blocks.push({ ...block('rebates', '最近返利'), show: 'member' })
  } else page.blocks.push(block('text', '活动说明', '在这里填写活动时间、参加方式和奖励规则。'))
  return record
}
export function interpolate(s: string, values: Record<string, string | number | undefined>) {
  return s.replace(/{{\s*([\w.]+)\s*}}/g, (_, key: string) =>
    Object.hasOwn(values, key) ? String(values[key] ?? '—') : '—',
  )
}
export function formatCountdown(endsAt: string | null, now: number) {
  if (!endsAt) return '长期有效'
  const seconds = Math.ceil((Date.parse(endsAt) - now) / 1000)
  if (!Number.isFinite(seconds) || seconds <= 0) return '已结束'
  const days = Math.floor(seconds / 86400)
  const clock = [Math.floor(seconds / 3600) % 24, Math.floor(seconds / 60) % 60, seconds % 60]
    .map((v) => String(v).padStart(2, '0'))
    .join(':')
  return days ? `${days} 天 ${clock}` : clock
}

export function levels(text: string) {
  return [
    ...new Set(
      text
        .split(/[,，\s]+/)
        .map(Number)
        .filter((x) => Number.isFinite(x) && x > 0),
    ),
  ].sort((a, b) => a - b)
}
export function cells(text: string) {
  return text
    .split('\n')
    .filter((s) => s.trim())
    .map((line) => line.split('|').map((v) => v.trim()))
}

export function tierProgress(thresholds: number[], amount: number) {
  const next = thresholds.findIndex((n) => n > amount)
  if (!thresholds.length || !Number.isFinite(amount)) return { next: -1, percent: 0 }
  if (next < 0) return { next, percent: 100 }
  if (!next) return { next, percent: 0 }
  const from = thresholds[next - 1]!
  return {
    next,
    percent: (100 * (next - 1 + (amount - from) / (thresholds[next]! - from))) / (thresholds.length - 1),
  }
}
export function campaignTiers(items: PublicCampaign[], start: string | null) {
  const historical = !!items[0]?.includeHistory
  const invite = items.every((c) => Number(c.minPaidInvitees) > 0)
  // Only compare totals over the same time interval as the campaign.
  if (
    !invite &&
    !items.every(
      (c) =>
        c.startsAt &&
        !!c.includeHistory === historical &&
        (historical || (start && Date.parse(c.startsAt) === Date.parse(start))) &&
        (c.endsAt ?? '') === (items[0]?.endsAt ?? '') &&
        Number(c.rechargeThreshold) > 0,
    )
  )
    return []
  const tiers = items
    .map((c) => ({ c, threshold: Number(invite ? c.minPaidInvitees : c.rechargeThreshold), invite }))
    .sort((a, b) => a.threshold - b.threshold)
  return new Set(tiers.map((t) => t.threshold)).size === tiers.length ? tiers : []
}
