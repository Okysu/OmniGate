import { describe, expect, it } from 'vitest'
import type { UsageDay, UsageRow } from './types'
import { periodStart, usageSeries } from './usage'

const now = new Date('2026-12-31T10:00:00Z')
const row = (date: string) => ({ date, requests: 2, inputTokens: 10, cacheReadTokens: 5, cacheWriteTokens: 1, outputTokens: 3 }) as UsageRow & UsageDay

describe('usage history', () => {
  it('starts periods on UTC days', () => {
    expect(['month', '90d', 'year', 'all'].map(p => periodStart(p as never, now))).toEqual(['2026-12-01', '2026-10-03', '2026-01-01', undefined])
  })
  it('fills days, and adds up months for long periods', () => {
    const days = usageSeries([row('2026-12-30')], '2026-12-29', now)
    expect(days.map(p => p.requests)).toEqual([0, 2, 0])
    const months = usageSeries([row('2025-11-30'), row('2026-01-01'), row('2026-01-31')], undefined, now)
    expect(months).toHaveLength(14)
    expect(months[0]!.label).toBe('2025-11')
    expect(months[2]).toEqual({ label: '2026-01', input: 22, cache: 10, output: 6, requests: 4 })
    expect(usageSeries([], undefined, now)).toEqual([])
  })
})
