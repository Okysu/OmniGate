import type { RuleUsage, UsageForecast } from './types'
import { describe, expect, it } from 'vitest'
import { forecastRow, forecastSummary } from './quotaForecast'

const now = Date.parse('2026-12-26T13:12:00Z')
const iso = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
const money = (value: string) => '$' + value
function rule(overrides: Partial<UsageForecast> = {}): RuleUsage {
  return {
    id: 'hour', label: '5 小时额度', meter: 'charge', window: { kind: 'session', duration: '5h' },
    limit: '4', models: [], modelWeights: {}, used: '1.28', remaining: '2.72', exceeded: false,
    windowStart: iso(-102), resetsAt: iso(198),
    forecast: { asOf: iso(0), through: iso(198), days: 0, rate: '0.6', budget: '0.824', left: '0.74', ...overrides },
  }
}

describe('subscription window forecast', () => {
  it('keeps measured usage, elapsed time and expected additional spend separate', () => {
    const row = forecastRow(rule(), now, money)!
    expect(row.used).toBeCloseTo(0.32)
    expect(row.elapsed).toBeCloseTo(0.34)
    expect(row.projected).toBeCloseTo(0.495)
    expect(row.result).toContain('$0.74')
    expect(row.remainingTokens).toBe('')
    expect(forecastRow(rule({ remainingTokens: 135000000 }), now, money)?.remainingTokens).toBe('约可用 1.35 亿 Token')
    expect(forecastSummary([row], 1)?.text).toContain('够用到刷新')
    expect(forecastSummary([row], 2)).toBeNull()
  })
  it('warns about the earliest threatened rule even before usage crosses the time marker', () => {
    const earlier = forecastRow(rule({ exhaustsAt: iso(75), left: '0' }), now, money)!
    const later = forecastRow({ ...rule({ exhaustsAt: iso(99), left: '0' }), label: '国模额度' }, now, money)!
    const title = forecastSummary([later, earlier], 2)
    expect(title?.warn).toBe(true)
    expect(title?.text).toContain('5 小时额度')
    expect(title?.detail).toContain('$0.824')
    expect(forecastSummary([forecastRow(rule({ left: '0.19' }), now, money)!], 1)?.warn).toBe(true)
  })
  it('uses expiry when there is no usable reset, and never compares Flow credit to elapsed time', () => {
    const row = forecastRow(rule({ through: iso(87) }), now, money)!
    expect(row.end).toBe('到期')
    expect(row.elapsed).toBeCloseTo(102 / 189)
    const flow = forecastRow({ ...rule({ days: 7 }), window: { kind: 'flow', perHour: '0.31' } }, now, money)!
    expect(flow.elapsed).toBeNull()
    expect(flow.used).toBeCloseTo(0.68)
    expect(flow.projected).toBe(0)
    expect(flow.recovery).toContain('$0.31')
    expect(flow.end).toBe('补满')
    const pack = forecastRow({ ...rule(), resetsAt: null, window: { kind: 'lifetime' } }, now, money)!
    expect(pack.end).toBe('到期')
  })
  it('does not invent a result for sparse, stale or unsupported windows', () => {
    const sparse = forecastRow(rule({ rate: undefined, left: undefined }), now, money)!
    expect(sparse.ready).toBe(false)
    expect(forecastSummary([sparse], 1)).toBeNull()
    expect(forecastRow(rule(), now + 6 * 60_000, money)).toBeNull()
    expect(forecastRow(rule({ through: iso(0) }), now, money)).toBeNull()
    expect(forecastRow(rule({ exhaustsAt: iso(-1) }), now, money)).toBeNull()
    expect(forecastRow({ ...rule(), windowStart: null }, now, money)).toBeNull()
    expect(forecastRow({ ...rule(), exceeded: true }, now, money)).toBeNull()
    expect(forecastRow({ ...rule(), window: { kind: 'rolling' } }, now, money)).toBeNull()
  })
})
