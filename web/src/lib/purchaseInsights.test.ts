import type { PlanReplay, PurchaseOption, QuotaWindow } from './types'
import { describe, expect, it } from 'vitest'
import { buildPurchaseCards } from './purchase'
import { compareGroup, planFits } from './purchaseInsights'

function offer(id: string, price: string, window: QuotaWindow = { kind: 'session', duration: '7d' }): PurchaseOption {
  return {
    plan: {
      id, name: id, group: 'group', duration: '30d', listPrice: '99', description: '', models: ['m'],
      rules: [{ id: 'w', label: '周额度', meter: 'charge', window, limit: '30', models: [], modelWeights: {} }],
      stackable: false,
    },
    purchasable: true, price, action: 'new', renewSubscriptionId: null, currentEndsAt: null, newEndsAt: null, upgrades: [],
  }
}

function row(planId: string, changes: Partial<PlanReplay> = {}): PlanReplay {
  return {
    planId, days: [...Array(27).fill(0), 1, 1, 1], requests: 10, groupRequests: 10,
    recent: { requests: 10, input: 100, output: 10, cacheRead: 80 },
    tokenEstimates: { w: 150000000 }, ...changes,
  }
}

function compare(plans: PurchaseOption[], history: PlanReplay[], held: string[] = []) {
  const cards = buildPurchaseCards({ available: '5', currency: 'USD', plans })
  const fits = planFits(cards, history)
  return { fits, result: compareGroup(cards, fits, new Set(held)) }
}

describe('personalized store comparison', () => {
  it('counts active days, gives the limiting rule and uses real window units', () => {
    const { fits, result } = compare([offer('a', '6'), offer('b', '10')], [
      row('a', { days: [...Array(27).fill(0), 1, 2, 1], shortByRule: { w: 3 } }), row('b'),
    ])
    expect(fits.get('a')).toMatchObject({
      active: 3, short: 1, covered: 2, bottleneck: '周额度', hitRate: '80.0%',
      estimates: [{ title: '每 7 天', tokens: '1.5 亿' }],
    })
    expect(result?.choice?.plan.id).toBe('b')
  })

  it('keeps a fitting current plan, otherwise uses the cheapest full price after discounts', () => {
    const plans = [offer('pro', '19.000000002'), offer('plus', '19.000000001')]
    const data = [row('pro'), row('plus')]
    expect(compare(plans, data).result?.choice?.plan.id).toBe('plus')
    expect(compare(plans, data, ['pro']).result?.choice?.plan.id).toBe('pro')
    plans[0]!.action = 'renew'
    expect(compare(plans, data).result?.choice?.current).toBe(true)
  })

  it('does not promote a sold-out, supplemental, short-term or partial plan', () => {
    const pack = offer('pack', '1')
    pack.plan.stackable = true
    const sold = offer('sold', '1')
    sold.plan.stock = 0
    const short = offer('trial', '2')
    short.plan.duration = '7d'
    const plans = [pack, sold, short, offer('total', '1', { kind: 'lifetime' }), offer('limited', '2'), offer('main', '39')]
    const { result, fits } = compare(plans, plans.map(p => row(p.plan.id, { requests: p.plan.id === 'limited' ? 6 : 10 })))
    expect(fits.has('sold')).toBe(false)
    expect(fits.has('pack')).toBe(true)
    expect(result?.choice?.plan.id).toBe('main')
  })

  it('leaves a light wallet user on pay as you go and avoids unsupported recommendations', () => {
    const a = offer('a', '9')
    expect(compare([a], [row('a', { walletOnlyTotal: '8.5' })]).result?.wallet?.spent).toBe('8.5')
    expect(compare([a], [row('a', { requests: 4, groupRequests: 4 })]).result?.choice).toBeNull()
    expect(compare([a], [row('a', { days: [...Array(29).fill(0), 1] })]).result?.choice).toBeNull()
    expect(compare([a], [row('a', { requests: 8 })]).result?.choice).toBeNull()
    expect(compare([a], []).result).toBeNull()
  })

  it('labels Flow capacity separately and handles missing input', () => {
    const plan = offer('flow', '49', { kind: 'flow', initial: '10', perHour: '1', every: '30d' })
    const { fits } = compare([plan], [row('flow', { recent: { requests: 5, input: 0, output: 2, cacheRead: 0 } })])
    expect(fits.get('flow')).toMatchObject({ hitRate: '—', estimates: [{ title: '存满后' }] })
  })
})
