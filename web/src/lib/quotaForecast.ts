import type { MoneyFormatter } from './quota'
import type { RuleUsage } from './types'
import { formatClock, formatMeterAmount, meterUnit, remainingText, usageRatio } from './quota'

const MINUTE = 60_000

export interface ForecastNote {
  /** One sentence: does the quota last until it comes back? */
  text: string
  /** Runs out, or nearly runs out, before that. */
  warn: boolean
  /** Hover text: the pace behind it and the pace that would last. */
  detail: string
}

function gap(ms: number): string {
  const minutes = Math.max(1, Math.floor(ms / MINUTE))
  if (minutes < 60)
    return `${minutes} 分钟`
  const hours = Math.floor(minutes / 60)
  return hours < 48 ? `${hours} 小时` : `${Math.floor(hours / 24)} 天`
}

/**
 * The forecast of one quota in one sentence, or null when there is nothing honest to say
 * (too few records, stale data, window not started, already used up).
 */
export function forecastNote(rule: RuleUsage, now: number, money: MoneyFormatter): ForecastNote | null {
  const f = rule.forecast
  if (!f || !rule.windowStart || rule.exceeded || rule.window.kind === 'rolling' || f.left == null || f.rate == null || f.budget == null)
    return null
  const through = Date.parse(f.through)
  const asOf = Date.parse(f.asOf)
  if (!(through > Date.parse(rule.windowStart) && through > now && asOf <= now + 5 * MINUTE && now - asOf < 5 * MINUTE))
    return null

  const flow = rule.window.kind === 'flow'
  const end = rule.resetsAt && Date.parse(rule.resetsAt) === through ? (flow ? '补满' : '重置') : '到期'
  const amount = (v: string) => `${formatMeterAmount(rule.meter, v, money)}${meterUnit(rule.meter, rule)}`
  const span = f.days ? '天' : '小时'
  const detail = `近期平均每${span}用 ${amount(f.rate)}；每${span}不超过 ${amount(f.budget)} 可以用到${end}`

  if (f.exhaustsAt) {
    const hit = Date.parse(f.exhaustsAt)
    if (!(hit > now && hit < through))
      return null
    return { warn: true, text: `按近期速度，约 ${formatClock(f.exhaustsAt, now)} 用完，比${end}早 ${gap(through - hit)}`, detail }
  }
  const left = usageRatio(f.left, rule.limit)
  if (flow && left >= 0.1)
    return { warn: false, text: `按近期速度，能撑到${end}`, detail }
  return { warn: left < 0.1, text: `按近期速度，能撑到${end}，届时${remainingText(Math.max(left, 0.001))}`, detail }
}
