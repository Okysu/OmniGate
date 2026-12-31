import type { UsageDay, UsageRow } from './types'

export type UsagePeriod = 'month' | '90d' | 'year' | 'all'
export const USAGE_PERIODS: Record<UsagePeriod, string> = { 'month': '本月', '90d': '近 90 天', 'year': '今年', 'all': '全部' }

/** First day (UTC, inclusive) of a period; undefined = from the beginning. */
export function periodStart(period: UsagePeriod, now = new Date()): string | undefined {
  const y = now.getUTCFullYear()
  const at = { 'month': Date.UTC(y, now.getUTCMonth(), 1), '90d': Date.UTC(y, now.getUTCMonth(), now.getUTCDate() - 89), 'year': Date.UTC(y, 0, 1), 'all': NaN }[period]
  return Number.isNaN(at) ? undefined : new Date(at).toISOString().slice(0, 10)
}

export interface UsagePoint { label: string, input: number, cache: number, output: number, requests: number }

/** Columns without gaps: days up to about a quarter, months beyond that. */
export function usageSeries(daily: (UsageRow & UsageDay)[], from: string | undefined, now = new Date()): UsagePoint[] {
  const first = from ?? daily[0]?.date
  if (!first) return []
  const today = now.toISOString().slice(0, 10)
  const last = daily.length && daily.at(-1)!.date > today ? daily.at(-1)!.date : today
  const byMonth = (Date.parse(last) - Date.parse(first)) / 86400_000 > 92
  const points = new Map<string, UsagePoint>()
  const cur = new Date(first)
  if (byMonth) cur.setUTCDate(1)
  const cut = byMonth ? 7 : 10
  while (cur.toISOString().slice(0, cut) <= last.slice(0, cut)) {
    const label = cur.toISOString().slice(0, cut)
    points.set(label, { label, input: 0, cache: 0, output: 0, requests: 0 })
    if (byMonth) cur.setUTCMonth(cur.getUTCMonth() + 1)
    else cur.setUTCDate(cur.getUTCDate() + 1)
  }
  for (const d of daily) {
    const p = points.get(d.date.slice(0, cut))
    if (!p) continue
    p.input += d.inputTokens + d.cacheWriteTokens
    p.cache += d.cacheReadTokens
    p.output += d.outputTokens
    p.requests += d.requests
  }
  return [...points.values()]
}
