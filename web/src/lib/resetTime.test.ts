import { describe, expect, it } from 'vitest'
import type { ResetTimeForm } from './resetTime'
import { canAdjustReset, resetTimeBody, resetTimeLabel } from './resetTime'

const form: ResetTimeForm = {
  kind: 'both', mode: 'fixed', fixed: '2026-12-16T00:00',
  includeUnstarted: true, amount: '2', unit: 'h', note: '  统一时间  ',
}
const target = { ids: ['s1', 's2'] }

describe('subscription reset time', () => {
  it('selects session windows by duration independently of custom rule IDs', () => {
    expect(canAdjustReset({ kind: 'session', duration: '300m' }, '5h')).toBe(true)
    expect(canAdjustReset({ kind: 'session', duration: '168h' }, 'weekly')).toBe(true)
    expect(canAdjustReset({ kind: 'session', duration: '7d' }, '5h')).toBe(false)
    expect(canAdjustReset({ kind: 'rolling', duration: '5h' })).toBe(false)
    expect(canAdjustReset({ kind: 'lifetime' })).toBe(false)
  })

  it('sends Beijing time independently of the browser timezone', () => {
    expect(resetTimeBody(target, form)).toEqual({
      target, kind: 'both', resetAt: '2026-12-15T16:00:00.000Z', includeUnstarted: true, note: '统一时间',
    })
    expect(resetTimeLabel('2026-12-15T16:00:00Z')).toContain('00:00:00')
    expect(resetTimeLabel(null)).toBe('尚未开始')
    expect(resetTimeBody(target, { ...form, fixed: '' })).toBeNull()
  })

  it('uses one signed offset per window, with no fixed time or idle opt-in', () => {
    const body = resetTimeBody(target, { ...form, mode: 'earlier' })
    expect(body).toEqual({ target, kind: 'both', note: '统一时间', offsetMinutes: -120 })
    expect(resetTimeBody(target, { ...form, mode: 'later', unit: 'd' })?.offsetMinutes).toBe(2880)
    for (const amount of ['0', 'x', -5, 367, 0.5])
      expect(resetTimeBody(target, { ...form, mode: 'later', unit: 'd', amount })).toBeNull()
  })
})
