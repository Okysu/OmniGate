import type { PurchaseCard } from './purchase'
import type { CatalogPlan, PlanReplay } from './types'
import { toNano } from './money'
import { durationMinutes, formatDuration, formatQuotaNumber, ruleTitle, windowShortLabel } from './quota'

/** A day with no requests never counts as a day the user could work. */
export function planFit(plan: CatalogPlan, replay: PlanReplay) {
  const active = replay.days.filter(Boolean).length
  const short = replay.days.filter(d => d === 2).length
  const unmatched = replay.groupRequests - replay.requests
  const estimates = []
  let bottleneck = ''
  let most = 0
  for (const rule of plan.rules) {
    const count = replay.shortByRule?.[rule.id] ?? 0
    if (count > most) {
      most = count
      bottleneck = ruleTitle(rule)
    }
    const tokens = replay.tokenEstimates?.[rule.id]
    if (!tokens)
      continue
    const w = rule.window
    const window = w.kind === 'flow' ? '存满后' : w.kind === 'session' ? `每 ${formatDuration(w.duration)}` : windowShortLabel(w)
    const title = rule.models.length && rule.label?.trim() ? rule.label.trim() : window
    estimates.push({ id: rule.id, title, tokens: formatQuotaNumber(tokens) })
  }
  const recent = replay.recent
  return {
    replay, active, short, covered: active - short, unmatched, bottleneck, estimates,
    hitRate: recent.input > 0 ? `${(100 * recent.cacheRead / recent.input).toFixed(1)}%` : '—',
  }
}
export type PlanFit = ReturnType<typeof planFit>

export function planFits(cards: PurchaseCard[], history: PlanReplay[]) {
  const byId = new Map(history.map(item => [item.planId, item]))
  const fits = new Map<string, PlanFit>()
  for (const { option: { plan }, direct } of cards) {
    const row = byId.get(plan.id)
    if (direct && plan.stock !== 0 && !plan.hidden && row?.days.some(Boolean))
      fits.set(plan.id, planFit(plan, row))
  }
  return fits
}

function monthlyPlan(plan: CatalogPlan) {
  return durationMinutes(plan.duration) === 30 * 1440 && !plan.stackable
    && plan.rules.some(r => r.window.kind !== 'lifetime')
}

// Each comparison is confined to one catalog group. Never rank a partial
// model match, an add-on or a one-off upgrade credit as a cheaper month.
export function compareGroup(cards: PurchaseCard[], fits: Map<string, PlanFit>, owned: Set<string>) {
  const candidates = cards.flatMap(({ direct, option: { plan } }) => {
    const fit = fits.get(plan.id)
    if (!direct || !monthlyPlan(plan) || !fit || fit.replay.days.length !== 30)
      return []
    return [{ plan, fit, price: direct.price, current: direct.action === 'renew' || owned.has(plan.id) }]
  })
  if (!candidates.length)
    return null
  const requests = Math.max(...candidates.map(c => c.fit.replay.groupRequests))
  const full = candidates.filter(c => !c.fit.unmatched && c.fit.active >= 3 && c.fit.replay.requests >= 5 && c.fit.short === 0)
  const choice = full.sort((a, b) => {
    if (a.current !== b.current)
      return a.current ? -1 : 1
    const diff = toNano(a.price) - toNano(b.price)
    return diff === 0n ? 0 : diff < 0n ? -1 : 1
  })[0]
  if (!choice) {
    const sparse = candidates.every(c => c.fit.active < 3 || c.fit.replay.requests < 5)
    const partial = candidates.every(c => c.fit.unmatched > 0)
    const reason = sparse ? '记录还少，满 3 个活跃日和 5 次请求再推荐。'
      : partial ? '没有一档能涵盖本组用过的全部模型。'
        : '暂时没有单份能完整覆盖的月套餐，可对比下方额度不足的天数。'
    return { requests, reason, choice: null, wallet: null }
  }
  const spent = choice.fit.replay.walletOnlyTotal
  if (!choice.current && spent && toNano(spent) <= toNano(choice.price))
    return { requests, reason: '按这段时间的用量，继续按量付费就好', choice: null, wallet: { spent, price: choice.price } }
  return { requests, reason: '', choice, wallet: null }
}
