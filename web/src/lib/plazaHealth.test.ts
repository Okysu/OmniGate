import { describe, expect, it } from 'vitest'
import { availabilityText, bucketRange, bucketText, HEAT_EMPTY_CLASS, HEAT_LEVELS, heatClass, speedText } from './plazaHealth'

describe('plaza health', () => {
  it('maps availability to heat levels', () => {
    expect(heatClass(null)).toBe(HEAT_EMPTY_CLASS)
    expect([0, 0.49, 0.5, 0.8, 0.95, 0.97, 0.995, 1].map(v => HEAT_LEVELS.findIndex(l => l.class === heatClass(v)))).toEqual([0, 0, 1, 2, 3, 4, 5, 5])
  })

  it('never rounds failures up to 100%', () => {
    expect(availabilityText(1)).toBe('100%')
    expect(availabilityText(0.9999)).toBe('99.9%')
    expect(availabilityText(0.29)).toBe('29%')
    expect(availabilityText(null)).toBe('—')
  })

  it('formats speed and buckets', () => {
    expect(speedText(8.04)).toBe('8.0 tok/s')
    expect(speedText(56.4)).toBe('56 tok/s')
    expect(bucketText(null)).toBe('无请求')
    expect(bucketText({ availability: 1, ttftMs: 850, tokensPerSecond: null })).toBe('可用 100% · 首字 850 ms')
    const from = new Date(2026, 11, 31, 7, 20).toISOString()
    expect(bucketRange({ from, bucketSeconds: 300 }, 1)).toBe('07:25–07:30')
  })
})
