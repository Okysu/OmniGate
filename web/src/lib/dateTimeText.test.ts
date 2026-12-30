import { describe, expect, it } from 'vitest'
import { clockText, dateOf, dateTimeLabel, timeOf, withDate } from './dateTimeText'

describe('wall-clock text of the date pickers', () => {
  it('reads the parts and ignores what is not a date', () => {
    expect(dateOf('2026-12-30T09:24')?.toString()).toBe('2026-12-30')
    expect(dateOf('')).toBeUndefined()
    expect(dateOf('2026-13-40')).toBeUndefined()
    expect(timeOf('2026-12-30T09:24:05')).toBe('09:24:05')
    expect(timeOf('2026-12-30')).toBe('')
  })
  it('keeps the time when the day changes and respects the minimum', () => {
    const day = dateOf('2026-12-31')!
    expect(withDate(day, '2026-12-30T09:24', '00:00')).toBe('2026-12-31T09:24')
    expect(withDate(day, '', '23:59')).toBe('2026-12-31T23:59')
    expect(withDate(day, '', '00:00', '2026-12-31T10:30')).toBe('2026-12-31T10:30')
    expect(withDate(day, '', '00:00', '2026-12-30T10:30')).toBe('2026-12-31T00:00')
  })
  it('reads the clock in the zone of the form', () => {
    const at = new Date('2026-12-30T20:05:09Z')
    expect(clockText(at, 'Asia/Shanghai')).toBe('2026-12-31T04:05:09')
    expect(clockText(at, 'UTC')).toBe('2026-12-30T20:05:09')
  })
  it('formats for display', () => {
    expect(dateTimeLabel('2026-12-30T09:24')).toBe('2026/12/30 09:24')
  })
})
