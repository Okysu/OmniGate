import type { AnnualReport, ReportLines } from './annualReport'
import { api } from './api'
import { campaignRewards, quotaPack, type Campaign, type PublicCampaign } from './benefits'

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
  /** Set for layout 'report': an annual report; blocks hold only its gifts. */
  report?: { year: number, model?: string }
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
export interface PageImage {
  id: string
  url: string
  model: string
  prompt: string
  createdAt: string
}
const admin = '/api/admin/benefits/pages'
export const pageApi = {
  list: () => api.get<{ items: RecordPage[] }>('/api/public/benefit-pages'),
  admin: () => api.get<{ items: RecordPage[] }>(admin),
  history: (slug: string) => api.get<{ items: RecordPage[] }>(admin + '/' + slug),
  save: (r: RecordPage, action: 'save' | 'publish' | 'offline') =>
    api.put<RecordPage>(admin + '/' + r.slug, { version: r.version, page: r.page, action }),
  progress: (slug: string) => api.get<Progress>('/api/benefits/pages/' + slug + '/progress'),
  report: (year: number) => api.get<AnnualReport>('/api/stats/report', { query: { year } }),
  /** Lines written by the page's model; empty = use the built-in ones. */
  words: (slug: string) => api.post<{ lines: ReportLines }>('/api/benefits/pages/' + slug + '/words'),
  models: () => api.get<{ text: string[], image: string[] }>('/api/admin/benefits/page-models'),
  images: () => api.get<{ items: PageImage[] }>('/api/admin/benefits/images'),
  draw: (input: { model: string, prompt: string, size: string }) => api.post<PageImage>('/api/admin/benefits/images', input),
}
/** Whether a block's audience includes this person; pool are the activities it looks at. */
export function blockAllowed(b: Block, pool: string[], who: { member: boolean, progress?: Progress, counts?: Record<string, number>, available?: Record<string, number> }) {
  const claimed = (id: string) => (who.counts?.[id] ?? 0) > 0
  switch (b.show) {
    case 'guest':
      return !who.member
    case 'member':
      return who.member
    case 'paid':
      return !!who.progress?.paid
    case 'claimed':
      return pool.some(claimed)
    case 'eligible':
      return pool.some((id) => who.available?.[id])
    case 'unclaimed':
      return who.member && !!who.counts && !pool.some(claimed)
    default:
      return true
  }
}
export function block(kind: Block['kind'], title: string = kinds[kind], text = ''): Block {
  return { kind, title, text, ids: [], columns: 2, show: 'all', tabs: false, target: '/console/store' }
}
export function linked(page: Topic) {
  return [...new Set(page.blocks.filter((b) => b.kind === 'campaigns').flatMap((b) => b.ids))]
}
/** Poster scenes drawn by TopicArt, with the accent colour that suits each. */
export const scenes = {
  plain: { name: '主题色', color: '#145c50' },
  winter: { name: '冬夜极光', color: '#0b2544' },
  dawn: { name: '山海日出', color: '#1f6478' },
  spring: { name: '新春灯火', color: '#a5182a' },
  steps: { name: '金币阶梯', color: '#0d6a5b' },
  stars: { name: '星轨营火', color: '#393575' },
  gift: { name: '见面礼盒', color: '#2450cf' },
}
export const presets = {
  report: { name: '年度报告', hint: '每人一份年度回顾、海报，可附一份礼物', scene: 'stars' },
  year: { name: '跨年活动', hint: '多组活动、奖励进度和跨年倒计时', scene: 'winter' },
  spring: { name: '新春有礼', hint: '充值加赠、新购与续费奖励', scene: 'spring' },
  recharge: { name: '累充加赠', hint: '一条阶梯讲清每档能拿多少', scene: 'steps' },
  welcome: { name: '新人见面礼', hint: '首充、首购奖励和上手步骤', scene: 'gift' },
  spark: { name: '星火计划', hint: '邀请阶梯、返利记录和邀请入口', scene: 'stars' },
  season: { name: '新版本 · 新季度', hint: '发布、周年和换季通用', scene: 'dawn' },
  blank: { name: '空白专题', hint: '从一段说明开始自己搭', scene: 'plain' },
} satisfies Record<string, { name: string, hint: string, scene: keyof typeof scenes }>
export type Preset = keyof typeof presets

const faqs = {
  pack: '奖励会影响原套餐吗？|额度包独立使用，不改变原套餐的额度和重置时间。',
  join: '如何参加？|查看各档奖励的领取条件和剩余份数。标注自动发放的奖励，达标后会自动到账。',
  recharge: '哪些充值会计入？|活动时间内兑换的余额码，以及管理员确认的真实充值。赠送和返利不计入。',
}

export function template(type: Preset, campaigns: Campaign[]): RecordPage {
  const scene = presets[type].scene
  const page: Topic = {
    title: '新专题',
    summary: '',
    startsAt: null,
    endsAt: null,
    cover: '',
    hideChildren: false,
    color: scenes[scene].color,
    gap: 40,
    radius: 20,
    blocks: [],
  }
  const record = { page, slug: '', live: 0, version: 0, savedAt: '' }
  const usable = campaigns.filter((c) => c.status !== 'archived')
  function group(title: string, items: Campaign[], extra: Partial<Block> = {}) {
    page.blocks.push({ ...block('campaigns', title), ids: items.map((c) => c.id), ...extra })
  }
  // Presets pick up the activities that fit; the editor shows samples for the rest.
  const by = (...kinds: string[]) => usable.filter((c) => c.trigger && kinds.includes(c.trigger.kind))
  function look(title: string, summary: string, badge: string) {
    Object.assign(page, { title, summary, badge, layout: 'featured', banner: scene })
  }
  function mine(title: string) {
    page.blocks.push({
      ...block('stats', title, '已获额度 | ${{campaign.reward.total}}\n已领活动 | {{activity.progress}}\n累计充值 | ¥{{campaign.recharge.total}}'),
      show: 'member',
      columns: 3,
    })
  }
  const faq = (...rows: string[]) => page.blocks.push(block('faq', '常见问题', rows.join('\n')))
  switch (type) {
    case 'report': {
      const year = new Date(Date.now() - 180 * 86400_000).getFullYear() // the first half still looks back
      record.slug = 'report-' + year
      Object.assign(page, { title: '我的 AI 年度报告', summary: '这一年问过的问题、熬过的夜和最常找的那个模型，都替你记着。', badge: '年度报告', layout: 'report', banner: scene, report: { year } })
      group('年度礼物', [], { icon: 'gift', display: 'choices', show: 'member' })
      break
    }
    case 'year': {
      record.slug = 'new-year-2027'
      look('向新而行 · 2027', '让 AI 的进步成为我们的进步。', '跨年限定')
      page.countdown = true
      const events = usable
        .filter((c) => /^(圣诞补给|跨年蓄势|长明计划|初见有礼|岁末足迹)/.test(c.title))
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
        const items = events.filter((c) => c.title.startsWith(name))
        if (name === '岁末足迹' && !items.length) continue
        group(name, items, { icon, defaultTab: icon === 'coins', display: icon === 'coins' || name === '岁末足迹' ? 'tiers' : 'choices' })
      }
      mine('我的跨年奖励')
      faq(faqs.pack, faqs.join, faqs.recharge)
      break
    }
    case 'spring':
      record.slug = 'spring'
      look('新春有礼', '灯火可亲，新的一年一起把想法做出来。', '新春限定')
      page.countdown = true
      group('充值加赠', by('totalRecharge', 'recharge'), { icon: 'coins', display: 'tiers', defaultTab: true })
      group('新购有礼', by('firstPurchase', 'new', 'purchase'), { icon: 'gift', display: 'choices' })
      group('续费有礼', by('renew', 'upgrade'), { icon: 'flame', display: 'choices' })
      mine('我的新春奖励')
      faq(faqs.pack, faqs.join, faqs.recharge)
      break
    case 'recharge':
      record.slug = 'recharge'
      look('充得越多，送得越多', '活动期间的充值自动累计，达到一档就送一档，每档都能领。', '累充加赠')
      page.countdown = true
      group('累充加赠', by('totalRecharge'), { icon: 'coins', display: 'tiers' })
      mine('我的累充奖励')
      faq(faqs.recharge, faqs.join, faqs.pack)
      break
    case 'welcome':
      record.slug = 'welcome'
      look('初次见面，请收下这份礼', '第一次充值或购买套餐，都有一份见面礼。', '新人专享')
      group('新人奖励', by('firstRecharge', 'firstPurchase', 'newDiscount'), { icon: 'gift', display: 'choices' })
      page.blocks.push(
        block('text', '三步开始使用', '**第一步** 注册并登录，在控制台创建密钥\n**第二步** 兑换余额或选购套餐，奖励按条件到账\n**第三步** 把地址和密钥填进常用的客户端，开始对话'),
        { ...block('button', '挑选套餐'), target: '/console/store' },
      )
      faq(faqs.join, faqs.pack)
      break
    case 'spark':
      record.slug = 'spark'
      look('星火计划', '邀请好友，点亮下一颗星。', '长期活动')
      group(
        '邀请阶梯',
        usable
          .filter((c) => c.conditions.minPaidInvitees)
          .sort((a, b) => Number(a.conditions.minPaidInvitees) - Number(b.conditions.minPaidInvitees)),
        { icon: 'star', display: 'tiers', target: 'invite' },
      )
      page.blocks.push(
        { ...block('stats', '我的邀请', '有效直邀 | {{invite.count}} 人\n累计返利 | ${{invite.reward}}'), show: 'member' },
        { ...block('rebates', '最近返利'), show: 'member' },
        { ...block('button', '邀请好友'), target: '/console/referral' },
      )
      break
    case 'season':
      record.slug = 'season'
      look('新的一季，继续向前', '写下这次更新或活动最想让人记住的一句话。', '本季活动')
      group('本季奖励', [], { icon: 'gift', display: 'choices' })
      page.blocks.push(block('text', '这次有什么不同', '## 亮点一\n用一两句话说明。\n## 亮点二\n用一两句话说明。'))
      faq(faqs.join, faqs.pack)
      break
    default:
      page.blocks.push(block('text', '活动说明', '在这里填写活动时间、参加方式和奖励规则。'))
  }
  return record
}

/** Stand-ins shown by the editor until a block is linked to real activities. */
export function sampleCampaigns(b: Block): PublicCampaign[] {
  const sample = (i: number, title: string, amount: string, extra: Partial<PublicCampaign>): PublicCampaign => ({
    id: 'sample-' + i, title, description: '示例奖励', rewardType: 'bundle', reward: null, rewards: [{ type: 'balance', amount }],
    amount, price: '0', stock: 30 - i * 6, perUserLimit: 1, startsAt: '2020-01-01T00:00:00Z', endsAt: null, requirements: [], ...extra,
  })
  if (b.target === 'invite') return [3, 10, 30].map((n, i) => sample(i, '示例档位', String([5, 20, 80][i]), { minPaidInvitees: n, automatic: true }))
  if (b.display === 'tiers') return [30, 100, 200, 500].map((n, i) => sample(i, '示例档位', String([5, 20, 50, 150][i]), { rechargeThreshold: String(n), automatic: true }))
  return ['轻享', '进阶', '畅行'].map((n, i) => sample(i, '示例 · ' + n, String([5, 10, 25][i]), {}))
}
/** The few facts worth saying next to the title. */
export function pageFacts(items: PublicCampaign[]) {
  const open = items.filter((c) => c.stock !== 0)
  const top = Math.max(0, ...open.flatMap((c) => campaignRewards(c).map((r) => Number(r.type === 'balance' ? r.amount : quotaPack(r)?.amount ?? 0))).filter(Number.isFinite))
  const stock = items.reduce((sum, c) => sum + c.stock, 0)
  return [
    ...(top ? [{ label: '单份最高', value: '$' + top }] : []),
    ...(items.length && items.every((c) => c.stock >= 0) ? [{ label: '剩余份数', value: String(stock) }] : []),
    ...(items.length > 1 ? [{ label: '可领奖励', value: items.length + ' 项' }] : []),
  ]
}
/** How far the way from the previous tier to each tier has been covered, in percent. */
export function tierFills(thresholds: number[], amount: number) {
  return thresholds.map((n, i) => {
    const from = thresholds[i - 1] ?? 0
    return Number.isFinite(amount) ? Math.min(100, Math.max(0, (100 * (amount - from)) / (n - from))) : 0
  })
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
export function countdownParts(endsAt: string | null, now: number) {
  const seconds = Math.ceil((Date.parse(endsAt ?? '') - now) / 1000)
  if (!Number.isFinite(seconds) || seconds <= 0) return []
  return [
    { unit: '天', value: Math.floor(seconds / 86400) },
    { unit: '时', value: Math.floor(seconds / 3600) % 24 },
    { unit: '分', value: Math.floor(seconds / 60) % 60 },
    { unit: '秒', value: seconds % 60 },
  ].map((p) => ({ ...p, value: String(p.value).padStart(2, '0') }))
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
