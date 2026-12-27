import { describe, expect, it } from 'vitest'
import { conditions, emptyRoute, presets, routeError, simulateRoute } from './modelRoutes'

const catalog = ['gpt-6.2-sol', 'gpt-6.3-astra', 'deepseek-flash']
const sample = { prior: 'none' as const, high: false, size: 32, tools: false }

describe('personal model route presets', () => {
  it('offers ready-to-copy routes without selecting arbitrary unknown models', () => {
    const all = presets(catalog)
    expect(all.map(x => x.alias)).toEqual(['auto', 'fastmodel', 'code', 'batch', 'agent', 'balanced'])
    for (const r of all)
      expect(routeError(r, catalog, [])).toBe('')
    expect(presets(['unknown']).every(x => !x.primary && !x.advanced)).toBe(true)
    expect(all[1]?.allowAlternate).toBe(false)
    expect(all.every(r => !r.allowAlternate)).toBe(true)
  })

  it('previews initial choice and cached follow-ups', () => {
    const r = { ...emptyRoute(), alias: 'auto', primary: 'a', advanced: 'b' }
    expect(simulateRoute(r, { ...sample, size: 128 }).advanced).toBe(true)
    expect(simulateRoute(r, { ...sample, size: 127 }).advanced).toBe(false)
    expect(simulateRoute(r, { ...sample, high: true, prior: 'primary' }).advanced).toBe(false)
    expect(simulateRoute({ ...r, mode: 'upgrade' }, { ...sample, high: true, prior: 'primary' }).advanced).toBe(true)
    expect(simulateRoute({ ...r, mode: 'upgrade' }, { ...sample, prior: 'advanced' }).advanced).toBe(true)
    expect(simulateRoute({ ...r, mode: 'dynamic' }, { ...sample, prior: 'advanced' }).advanced).toBe(false)
    expect(simulateRoute({ ...r, tools: true }, { ...sample, tools: true }).advanced).toBe(true)
    expect(conditions({ ...r, tools: true })).toContain('声明工具')
  })

  it('rejects collisions, incomplete conditions and missing models', () => {
    const r = { ...emptyRoute(), primary: 'a', advanced: 'b', alias: 'auto' }
    for (const change of [{ alias: 'a' }, { alias: 'a/x' }, { advanced: 'a' }, { advanced: 'x' }, { thresholdKiB: -1 }, { thresholdKiB: 0, highReasoning: false }])
      expect(routeError({ ...r, ...change }, ['a', 'b'], [])).not.toBe('')
    expect(routeError(r, ['a', 'b'], [r])).not.toBe('')
  })
})
