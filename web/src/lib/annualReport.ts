/** One person's year (GET /api/stats/report). Requests are successful model requests; days are UTC+8. */
export interface AnnualReport {
  year: number
  joinedAt: string
  requests: number
  tokens: number
  outputTokens: number
  cacheReadTokens: number
  images: number
  spent: string
  activeDays: number
  streak: number
  beats: number | null
  days: { date: string, requests: number, tokens: number, active: boolean }[]
  hours: number[]
  nightDays: number
  latestNight: string | null
  models: { name: string, requests: number, tokens: number }[]
  modelCount: number
  clients: { name: string, requests: number, tokens: number }[]
  detailSince: string | null
}

export type ReportLine = 'persona' | 'days' | 'tokens' | 'models' | 'hours' | 'peak' | 'partner' | 'closing'
export type ReportLines = Partial<Record<ReportLine, string>>

/** 12345678 → { value: '1234.6', unit: '万' } */
export function chineseCount(n: number): { value: string, unit: string } {
  const cut = (v: number) => v.toFixed(1).replace(/\.0$/, '')
  if (n >= 1e8) return { value: cut(n / 1e8), unit: '亿' }
  if (n >= 1e4) return { value: cut(n / 1e4), unit: '万' }
  return { value: String(n), unit: '' }
}
export function chineseDate(date: string) {
  const [, m, d] = date.split('-').map(Number)
  return `${m} 月 ${d} 日`
}
export const busiestDay = (r: AnnualReport) => r.days.reduce<AnnualReport['days'][number] | null>((best, d) => (d.requests > (best?.requests ?? 0) ? d : best), null)
export const peakHour = (r: AnnualReport) => r.hours.indexOf(Math.max(...r.hours))
export function monthlyRequests(r: AnnualReport) {
  const months = Array.from({ length: 12 }, () => 0)
  for (const d of r.days) months[Number(d.date.slice(5, 7)) - 1]! += d.requests
  return months
}
/** Every day of the year in weeks starting on Monday; level 0-4, null outside the year. */
export function yearWeeks(r: AnnualReport) {
  const byDate = new Map(r.days.map(d => [d.date, d]))
  const top = Math.max(1, ...r.days.map(d => d.requests))
  const day = new Date(Date.UTC(r.year, 0, 1))
  const cells: ({ date: string, level: number } | null)[] = Array.from({ length: (day.getUTCDay() + 6) % 7 }, () => null)
  while (day.getUTCFullYear() === r.year) {
    const date = day.toISOString().slice(0, 10)
    const d = byDate.get(date)
    // Requests span orders of magnitude; the square root keeps quiet days visible.
    cells.push({ date, level: d ? Math.max(1, Math.ceil(4 * Math.sqrt(d.requests / top))) : 0 })
    day.setUTCDate(day.getUTCDate() + 1)
  }
  return Array.from({ length: Math.ceil(cells.length / 7) }, (_, i) => cells.slice(i * 7, i * 7 + 7))
}

function nightHour(r: AnnualReport) {
  // The server answers in UTC+8, whatever the browser's time zone.
  return Number(r.latestNight?.slice(11, 13))
}
export function latestNight(r: AnnualReport) {
  return r.latestNight ? `${chineseDate(r.latestNight.slice(0, 10))}，凌晨 ${nightHour(r)} 点` : ''
}

const share = (part: number, all: number) => (all > 0 ? part / all : 0)

export function persona(r: AnnualReport): string {
  const top = r.models[0]
  const morning = r.hours.slice(5, 9).reduce((a, b) => a + b, 0)
  if (!r.requests) return '蓄势待发的人'
  if (r.nightDays >= 5 && share(r.nightDays, r.activeDays) >= 0.3) return '深夜造梦师'
  if (share(morning, r.requests) >= 0.3) return '晨光行动派'
  if (r.streak >= 30) return '全勤守望者'
  if (r.images >= 100) return '赛博画师'
  if (r.modelCount >= 10) return '模型收藏家'
  if (r.requests >= 100 && share(top?.requests ?? 0, r.requests) >= 0.9) return '从一而终派'
  if (share(r.cacheReadTokens, r.tokens) >= 0.7) return '缓存精算师'
  if (r.activeDays >= 100) return '长期主义者'
  if (share(r.requests, r.activeDays) >= 200) return '火力全开型'
  return '好奇心玩家'
}

/** Built-in lines, chosen by the person's own numbers. The same report always reads the same. */
export function reportLines(r: AnnualReport, site: string): Record<ReportLine, string> {
  const seed = r.requests + r.activeDays * 7 + r.year
  const pick = (...lines: string[]) => lines[seed % lines.length]!
  const top = r.models[0]
  const hour = peakHour(r)
  const client = r.clients[0]?.name
  const cached = share(r.cacheReadTokens, r.tokens)
  return {
    persona: persona(r),
    days: r.streak >= 30
      ? pick('连续这么多天报到，闹钟都没你准时。', '打卡这件事，你比很多人认真得多。')
      : r.activeDays >= 100
        ? pick('一年里的很多个普通日子，都有你敲下的一句提问。', '来得勤，走得晚，这里快成你的第二张书桌了。')
        : r.activeDays >= 20
          ? pick('不必天天见面，需要的时候都在。', '你来的每一天，都带着一个新问题。')
          : pick('来得不算多，每次都有正事。', '故事刚开了个头，好戏在后面。'),
    tokens: r.tokens >= 1e8
      ? pick('要是都印成书，书架得先换个结实的。', '这个数字说出去，像是在报某个小城的人口。')
      : r.tokens >= 1e6
        ? pick('有些话你对人没说过，对模型说了好几遍。', '一问一答之间，已经攒下几本大部头。')
        : pick('话不多，句句在点子上。', '轻装上阵，刚刚热身。'),
    models: !top
      ? ''
      : r.modelCount >= 10
        ? pick('见过的模型不少，最后总会回到它这里。', '你对新模型来者不拒，对它格外偏心。')
        : r.modelCount === 1
          ? pick('认定了就是它，别的看都没看一眼。', '一年只用一个模型，专一得让人感动。')
          : pick('遇事不决，你总是先问它。', '别的模型也很好，可惜先来的是它。'),
    hours: r.nightDays >= 30
      ? pick('月亮见过你改需求的样子。', '夜里的灵感确实好用，明年也记得睡觉。')
      : r.nightDays > 0
        ? pick('偶尔熬个夜，模型陪着你，没有一句怨言。', '那晚的问题，最后解决了吗？')
        : hour >= 5 && hour < 9
          ? pick('别人还在和闹钟谈判，你已经开始提问了。', '早起的人，先用上了空闲的模型。')
          : pick('从不在深夜打扰模型，作息好得值得表扬。', '到点就收工，这份自律很难得。'),
    peak: pick('那天到底发生了什么，只有你和模型知道。', '不知道那天在赶什么，希望结果配得上这份辛苦。', '键盘那天应该很想申请加班费。'),
    partner: cached >= 0.5 && client
      ? pick(`${client} 负责动手，缓存负责替你省钱。`, `有 ${client} 干活，有缓存记事，你只管想下一步。`)
      : cached >= 0.5
      ? pick('同样的上下文不付两次全价，你很会过日子。', '缓存记得你说过的话，钱包也记得你省下的钱。')
      : client
        ? pick('好搭档不用多介绍，打开就能开工。', '它负责动手，你负责想得更远。')
        : pick('你喜欢自己动手，连客户端都不必介绍。', '接口在手，剩下的都自己来。'),
    closing: pick(`新的一年，愿你的每个好想法都能跑通。${site}继续在这里等你。`, `谢谢你把这一年的问题交给${site}。明年见，带上新的好奇心。`),
  }
}

/** Shown by the editor. */
export function sampleReport(year: number): AnnualReport {
  let s = 20270101
  const next = () => (s = (s * 16807) % 2147483647) / 2147483647
  const days: AnnualReport['days'] = []
  for (const d = new Date(Date.UTC(year, 0, 1)); d.getUTCFullYear() === year; d.setUTCDate(d.getUTCDate() + 1)) {
    const active = next() < (d.getUTCDay() % 6 ? 0.68 : 0.3)
    const requests = Math.ceil(next() ** 3 * 160 * (0.5 + d.getUTCMonth() / 12))
    if (active) days.push({ date: d.toISOString().slice(0, 10), requests, tokens: requests * 21000, active })
  }
  const requests = days.reduce((a, d) => a + d.requests, 0)
  const weights = [3, 2, 1, 0, 0, 0, 0, 1, 3, 8, 10, 9, 4, 5, 9, 11, 10, 7, 4, 5, 8, 11, 9, 6]
  const models = ['claude-opus-5-6', 'gpt-5.5', 'deepseek-flash', 'glm-5.3-flash', 'gemini-3-pro'].map((name, i) => ({ name, requests: Math.round(requests * [0.46, 0.22, 0.14, 0.1, 0.05][i]!), tokens: 0 }))
  return {
    year, requests, models, days, joinedAt: `${year}-02-11T04:00:00Z`, tokens: requests * 21000, outputTokens: requests * 900, cacheReadTokens: requests * 14500, images: 36,
    spent: '186.4', activeDays: days.length, streak: 19, beats: 0.87, hours: weights.map(w => Math.round((requests * w) / 126)), nightDays: 21,
    latestNight: `${year}-10-17T04:00:00+08:00`, modelCount: 14, clients: [{ name: 'Claude Code', requests: Math.round(requests * 0.7), tokens: 0 }], detailSince: null,
  }
}
