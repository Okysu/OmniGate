import type { MoneyFormatter } from './quota'
import type { RuleUsage } from './types'
import { formatDateTime } from './format'
import { formatMeterAmount, formatQuotaNumber, formatUntil, meterUnit, ruleTitle, usageRatio } from './quota'

const minute = 60_000

function formatGap(ms: number) {
  const minutes = Math.floor(ms / minute)
  if (minutes < 1)
    return '不到 1 分钟'
  if (minutes < 60)
    return `${minutes} 分钟`
  const hours = Math.floor(minutes / 60)
  if (hours < 24)
    return `${hours} 小时${minutes % 60 ? ` ${minutes % 60} 分钟` : ''}`
  return `${Math.floor(hours / 24)} 天${hours % 24 ? ` ${hours % 24} 小时` : ''}`
}

/** Keep the window boundary, stored balance and forecast from the same read.
 * Never imply that a refilling balance measures the passage of time. */
export function forecastRow(rule: RuleUsage, now: number, money: MoneyFormatter) {
  const f = rule.forecast
  if (!f || !rule.windowStart || rule.exceeded || rule.window.kind === 'rolling')
    return null
  const start = Date.parse(rule.windowStart)
  const through = Date.parse(f.through)
  const asOf = Date.parse(f.asOf)
  if (!(through > start && through > now && asOf <= now + 5 * minute && now - asOf < 5 * minute))
    return null
  const flow = rule.window.kind === 'flow'
  const end = rule.resetsAt && Date.parse(rule.resetsAt) === through ? (flow ? '补满' : '刷新') : '到期'
  const elapsed = flow ? null : Math.max(0, (now - start) / (through - start))
  const amount = (value: string) => formatMeterAmount(rule.meter, value, money) + meterUnit(rule.meter, rule)
  const used = usageRatio(flow ? rule.remaining : rule.used, rule.limit)
  const hit = f.exhaustsAt ? Date.parse(f.exhaustsAt) : null
  if (hit !== null && !(hit > now && hit < through))
    return null
  const ready = f.left != null && f.rate != null && f.budget != null
  const projected = ready && !flow ? Math.max(0, 1 - usageRatio(f.left!, rule.limit) - used) : 0
  const tight = ready && usageRatio(f.left!, rule.limit) < 0.1
  const span = f.days ? '天' : '小时'
  const sample = f.days ? `近 ${f.days} 天日均` : '近期每小时'
  const rate = ready ? `${sample}消耗 ${amount(f.rate!)}` : ''
  const recovery = flow && rule.window.perHour ? `每小时恢复 ${amount(rule.window.perHour)}` : ''
  const until = formatDateTime(f.through).slice(5, 16)
  const result = !ready ? '近期记录不足，暂不预测'
    : hit ? `预计${formatUntil(f.exhaustsAt!, now)}用完`
      : `预计${end}前还剩 ${amount(f.left!)}`
  return {
    rule, flow, ready, end, elapsed, projected, used, hit, tight, rate, recovery, result,
    name: ruleTitle(rule),
    earlyBy: hit ? formatGap(through - hit) : '',
    deadline: `${until} ${end}`,
    available: `${amount(rule.remaining)} / ${amount(rule.limit)}`,
    remainingTokens: f.remainingTokens ? `约可用 ${formatQuotaNumber(f.remainingTokens)} Token` : '',
    budget: ready ? `按剩余时间折算，每${span}约可用 ${amount(f.budget!)}` : '',
  }
}

export type ForecastRow = NonNullable<ReturnType<typeof forecastRow>>

/** Show the first threatened rule by name. Separate pools do not block each
 * other, and a healthy window cannot vouch for another with insufficient data. */
export function forecastSummary(rows: ForecastRow[], ruleCount: number) {
  const first = rows.filter(r => r.hit !== null).sort((a, b) => a.hit! - b.hit!)[0]
  if (first)
    return { warn: true, text: `${first.name}预计会在${first.end}前 ${first.earlyBy} 用完。`, detail: `${first.rate}，${first.budget}。` }
  const tight = rows.find(r => r.tight)
  if (tight)
    return { warn: true, text: `${tight.name}比较紧，预计${tight.end}前剩余不足 10%。`, detail: `${tight.rate}，${tight.budget}。` }
  if (!rows.length || rows.length !== ruleCount || rows.some(r => !r.ready))
    return null
  const sameEnd = rows.every(row => row.end === rows[0]!.end)
  const end = sameEnd ? rows[0]!.end : '本期结束'
  return { warn: false, text: rows.length > 1 ? `按当前节奏，各项额度预计都够用到${end}。` : `按当前节奏，预计够用到${end}。`, detail: '' }
}
