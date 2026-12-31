import { describe, expect, it } from 'vitest'
import { chineseCount, latestNight, monthlyRequests, persona, reportLines, sampleReport, yearWeeks, type AnnualReport } from './annualReport'

const empty: AnnualReport = { ...sampleReport(2026), requests: 0, tokens: 0, outputTokens: 0, cacheReadTokens: 0, images: 0, activeDays: 0, streak: 0, days: [], hours: Array.from({ length: 24 }, () => 0), nightDays: 0, latestNight: null, models: [], modelCount: 0, clients: [] }

describe('annual report', () => {
  it('formats counts', () => {
    expect([9999, 12000, 123456789].map(n => Object.values(chineseCount(n)).join(' '))).toEqual(['9999 ', '1.2 万', '1.2 亿'])
  })
  it('covers every day of the year once', () => {
    const r = sampleReport(2026)
    const cells = yearWeeks(r).flat().filter(c => !!c)
    expect(cells).toHaveLength(365)
    expect(cells.filter(c => c.level > 0)).toHaveLength(r.activeDays)
    expect(yearWeeks(sampleReport(2028)).flat().filter(Boolean)).toHaveLength(366)
    expect(monthlyRequests(r).reduce((a, b) => a + b, 0)).toBe(r.requests)
  })
  it('reads the server time zone', () => {
    expect(latestNight(sampleReport(2026))).toBe('10 月 17 日，凌晨 4 点')
  })
  it('describes the person by their numbers', () => {
    expect(persona(empty)).toBe('蓄势待发的人')
    expect(persona({ ...empty, requests: 50, activeDays: 10, nightDays: 6 })).toBe('深夜造梦师')
    expect(persona({ ...empty, requests: 50, activeDays: 40, streak: 31 })).toBe('全勤守望者')
    const lines = reportLines(sampleReport(2026), '本站')
    expect(lines).toEqual(reportLines(sampleReport(2026), '本站'))
    expect(Object.values(lines).every(Boolean)).toBe(true)
    expect(reportLines({ ...sampleReport(2026), nightDays: 0, latestNight: null }, '本站').hours).not.toMatch(/熬夜|月亮|那晚/)
  })
})
