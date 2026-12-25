import { api } from './api'
import type { Campaign } from './benefits'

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
}
export interface Topic {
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
    page.color = '#853529'
    const events = campaigns
      .filter((c) => /^(圣诞补给|跨年蓄势|长明计划|初见有礼)/.test(c.title) && c.status !== 'archived')
      .reverse()
    const methods = {
      圣诞补给: '付费月套餐自行领取',
      跨年蓄势: '累计兑换余额',
      长明计划: '续费或升级',
      初见有礼: '首次购买',
    }
    const rows = Object.entries(methods).map(([name, method]) => {
      const pools = new Map<string, number>()
      for (const c of events.filter((c) => c.title.startsWith(name))) {
        const key = c.planId ?? c.id
        pools.set(key, Math.max(pools.get(key) ?? 0, c.stock))
      }
      return [name, pools.size ? [...pools.values()].reduce((a, b) => a + b, 0) : '待配置', method].join(
        ' | ',
      )
    })
    page.blocks.push(block('table', '跨年奖励一览', ['活动 | 份数 | 参与方式', ...rows].join('\n')))
    page.startsAt = events[0]?.startsAt ?? null
    page.endsAt = events[0]?.endsAt ?? null
    page.blocks.push(block('timer', '距离专题结束'), {
      ...block(
        'stats',
        '我的跨年奖励',
        '已领取额度 | ${{campaign.reward.total}}\n累计兑换 | ¥{{campaign.recharge.total}}\n已领活动 | {{activity.progress}}',
      ),
      show: 'member',
      columns: 3,
    })
    for (const name of ['圣诞补给', '跨年蓄势', '长明计划', '初见有礼']) {
      if (name === '跨年蓄势')
        page.blocks.push({ ...block('progress', '累计兑换进度', '30,50,100,200'), show: 'member' })
      group(
        name,
        events.filter((c) => c.title.startsWith(name)),
      )
    }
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
