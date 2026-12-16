import { describe, expect, it } from 'vitest'
import { cacheLabel, tpsLabel, visibleColumns } from './logColumns'

const usage = { input: 100, cacheRead: 300, cacheWrite: 100, output: 60, estimated: false }
const log = { usage, stream: true, durationMs: 4000, ttftMs: 1000 }

describe('request log columns', () => {
  it('counts cache writes in total input and distinguishes misses from missing usage', () => {
    expect(cacheLabel(usage)).toBe('60.0%')
    expect(cacheLabel({ ...usage, cacheRead: 0 })).toBe('0.0%')
    expect(cacheLabel({ ...usage, cacheRead: 0, input: 0, cacheWrite: 0 })).toBe('—')
    expect(cacheLabel({ ...usage, estimated: true })).toBe('—')
  })
  it('uses streaming time or marks the non-streaming average', () => {
    expect(tpsLabel(log)).toBe('20.0')
    expect(tpsLabel({ ...log, stream: false })).toBe('≈15.0')
    for (const ttftMs of [null, 4000, 5000])
      expect(tpsLabel({ ...log, ttftMs })).toBe('—')
    expect(tpsLabel({ ...log, usage: { ...usage, output: 0 } })).toBe('—')
  })
  it('restores allowed preferences in table order, with safe defaults', () => {
    const saved = ['cost', 'tps', 'user', 'unknown', 'cache']
    expect(visibleColumns(false, saved).map(c => c.id)).toEqual(['cache', 'tps'])
    expect(visibleColumns(true, saved).map(c => c.id)).toEqual(['user', 'cache', 'tps', 'cost'])
    for (const stale of [null, [], ['user', 'cost'], 'cost'])
      expect(visibleColumns(false, stale).map(c => c.id)).toEqual(['time', 'model', 'channel', 'status', 'ttft', 'duration', 'tokens', 'cache', 'tps', 'charge'])
  })
})
