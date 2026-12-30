import type { RuleUsage, UsageForecast } from './types'
import { describe, expect, it } from 'vitest'
import { forecastNote } from './quotaForecast'

const now = Date.parse('2026-12-26T13:12:00Z')
const iso = (minutes: number) => new Date(now + minutes * 60_000).toISOString()
const money = (value: string) => `$${value}`
function rule(forecast: Partial<UsageForecast> = {}, extra: Partial<RuleUsage> = {}): RuleUsage {
  return {
    id: 'hour', label: '5 小时额度', meter: 'charge', window: { kind: 'session', duration: '5h' },
    limit: '4', models: [], modelWeights: {}, used: '1.28', remaining: '2.72', exceeded: false,
    windowStart: iso(-102), resetsAt: iso(198),
    forecast: { asOf: iso(0), through: iso(198), days: 0, rate: '0.6', budget: '0.824', left: '0.74', ...forecast }, ...extra,
  }
}

describe('forecastNote', () => {
  it('says what will be left when the quota lasts', () => {
    const note = forecastNote(rule(), now, money)!
    expect(note).toMatchObject({ warn: false, text: '按近期速度，能撑到重置，届时剩余 18%' })
    expect(note.detail).toContain('$0.6')
    expect(note.detail).toContain('$0.824')
    expect(forecastNote(rule({ left: '0.19' }), now, money)?.warn).toBe(true)
  })
  it('says when the quota runs out and how much too early', () => {
    const note = forecastNote(rule({ exhaustsAt: iso(75), left: '0' }), now, money)!
    expect(note.warn).toBe(true)
    expect(note.text).toMatch(/用完，比重置早 2 小时$/)
  })
  it('names the end that applies', () => {
    expect(forecastNote(rule({ through: iso(87) }), now, money)?.text).toContain('能撑到到期')
    expect(forecastNote(rule({ days: 7 }, { window: { kind: 'flow', perHour: '0.31' } }), now, money)?.text).toBe('按近期速度，能撑到补满')
  })
  it('still warns when a refilling quota nearly runs out', () => {
    const note = forecastNote(rule({ days: 7, left: '0.1' }, { window: { kind: 'flow', perHour: '0.31' } }), now, money)
    expect(note?.warn).toBe(true)
    expect(note?.text).toContain('能撑到补满，届时')
  })
  it('stays silent without a usable forecast', () => {
    expect(forecastNote(rule({ rate: undefined, left: undefined }), now, money)).toBeNull()
    expect(forecastNote(rule(), now + 6 * 60_000, money)).toBeNull()
    expect(forecastNote(rule({ through: iso(0) }), now, money)).toBeNull()
    expect(forecastNote(rule({ exhaustsAt: iso(-1) }), now, money)).toBeNull()
    expect(forecastNote(rule({}, { windowStart: null }), now, money)).toBeNull()
    expect(forecastNote(rule({}, { exceeded: true }), now, money)).toBeNull()
    expect(forecastNote(rule({}, { window: { kind: 'rolling' } }), now, money)).toBeNull()
  })
})
