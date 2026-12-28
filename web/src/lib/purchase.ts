// Plan purchase page (phase15-api.md §2–§3): view models for the plan cards, the
// confirm dialog and error messages. Pure functions; money formatting is injected
// (`useCurrency().money`) and amounts stay decimal strings (BigInt nano arithmetic).
import type { MoneyFormatter } from './quota'
import type { ActiveSubscription, CatalogPlan, PurchaseAction, PurchaseInput, PurchaseOption, PurchaseOptions, PurchaseResult } from './types'
import { errorMessage, isApiError } from './api'
import { formatDateTime } from './format'
import { amountSign, fromNano, isValidAmount, toNano } from './money'
import { durationMinutes, PLAN_ERROR_MESSAGES } from './quota'

export const PURCHASE_ACTION_LABELS: Record<PurchaseAction, string> = {
  new: '购买',
  renew: '续费',
  upgrade: '升级',
}

/** One thing the user can buy: a direct purchase / renewal, or an upgrade from a subscription. */
export interface PurchaseIntent {
  expectedLimits?: Record<string, string>
  memberDiscount?: boolean
  action: PurchaseAction
  planId: string
  planName: string
  /** Price shown to the user (sent back as `expectedPrice`). */
  price: string
  /** Upgrade source (null for new / renew). */
  fromSubscriptionId: string | null
  fromPlanName: string | null
  /** Renew: the current end date. */
  currentEndsAt: string | null
  /** End date after the purchase (upgrade: a new term starting now). */
  endsAt: string | null
  /** Upgrade: value of the unused old time deducted from the price. */
  credit: string | null
}

export interface PurchaseCard {
  option: PurchaseOption
  value: ReturnType<typeof planValue>
  requirementText: string
  /** Direct purchase / renewal, null when checkout isn't available. */
  direct: PurchaseIntent | null
  upgrades: PurchaseIntent[]
  /** Show the direct buy / renew button: hidden when the plan can be reached by upgrading (only the upgrade is offered). */
  showDirect: boolean
}

function hasPrice(v: string | null | undefined): v is string {
  return typeof v === 'string' && isValidAmount(v) && amountSign(v) > 0
}

/** Direct purchase (action `new` / `renew`) of an option, or null when it is not for sale. */
export function directIntent(o: PurchaseOption): PurchaseIntent | null {
  if (!o.purchasable || o.purchaseRequirement?.met === false || !hasPrice(o.price))
    return null
  return {
    action: o.action === 'renew' ? 'renew' : 'new',
    planId: o.plan.id,
    planName: o.plan.name,
    price: o.price,
    ...(o.purchaseRequirement?.quotaMode && { expectedLimits: Object.fromEntries(o.plan.rules.map(r => [r.id, r.limit])) }),
    ...(o.memberDiscount ? {memberDiscount: true} : {}),
    fromSubscriptionId: null,
    fromPlanName: null,
    currentEndsAt: o.action === 'renew' ? o.currentEndsAt : null,
    endsAt: o.newEndsAt,
    credit: null,
  }
}

/** Upgrades into an option's plan, cheapest first (the server already sorts; kept stable). */
export function upgradeIntents(o: PurchaseOption): PurchaseIntent[] {
  if (!o.purchasable || o.purchaseRequirement?.met === false)
    return []
  return (o.upgrades ?? [])
    .filter(u => hasPrice(u.price))
    .map(u => ({
      action: 'upgrade' as const,
      planId: o.plan.id,
      planName: o.plan.name,
      price: u.price,
      ...(u.memberDiscount ? {memberDiscount: true} : {}),
      fromSubscriptionId: u.fromSubscriptionId,
      fromPlanName: u.fromPlanName,
      currentEndsAt: null,
      endsAt: u.endsAt,
      credit: u.credit ?? null,
    }))
    .sort((a, b) => compareAmounts(a.price, b.price))
}

export function requirementText(req: PurchaseOption['purchaseRequirement']): string {
  if (!req)
    return ''
  const names = req.planNames.join('、') || '指定套餐'
  const parts: string[] = []
  const planMet = req.planMet ?? req.met
  if (req.kind === 'purchaseCount') {
    const progress = Math.min(req.progress ?? 0, req.count ?? 0)
    parts.push(`${names} 实付新购及续费累计 ${progress}/${req.count} 次${planMet ? '，已达标' : '，不含补差升级'}`)
  }
  else if (req.kind) {
    const type = req.kind === 'paidActive' ? '有效付费订阅' : '有效订阅'
    const target = req.planNames.length > 1 ? `${names} 中任一款的` : `${names} 的`
    parts.push(`${planMet ? '已持有' : '需持有'} ${target}${type}`)
  }
  if (req.memberLevels?.length) {
    const allowed = req.memberLevels.map(n => `Lv.${n}`).join('、')
    parts.push(`限 ${allowed} 购买，${req.currentLevel == null ? '星轨计划暂未开启' : `当前 Lv.${req.currentLevel}`}`)
  }
  if (req.quotaMode === 'level' && req.currentLevel != null)
    parts.push(`已按 Lv.${req.currentLevel} 计算额度，购买后锁定`)
  return parts.join(' · ')
}

export function buildPurchaseCards(opts: PurchaseOptions | null | undefined): PurchaseCard[] {
  return (opts?.plans ?? []).map((option) => {
    const direct = directIntent(option)
    const upgrades = upgradeIntents(option)
    return {
      option, direct, upgrades, showDirect: direct !== null && upgrades.length === 0,
      value: planValue(option.plan), requirementText: requirementText(option.purchaseRequirement),
    }
  })
}

/** Finds the same intent (same plan and upgrade source) in freshly loaded options. */
export function findIntent(opts: PurchaseOptions | null | undefined, planId: string, fromSubscriptionId: string | null): PurchaseIntent | null {
  const option = opts?.plans.find(p => p.plan.id === planId)
  if (!option)
    return null
  if (fromSubscriptionId === null)
    return directIntent(option)
  return upgradeIntents(option).find(i => i.fromSubscriptionId === fromSubscriptionId) ?? null
}

/** Button text: "购买" / "续费" / "从 Go 升级 · 补差价 $3.000". */
export function intentButtonLabel(i: PurchaseIntent, money: MoneyFormatter): string {
  if (i.action === 'upgrade')
    return `从 ${i.fromPlanName ?? '当前套餐'} 升级 · 补差价 ${money(i.price)}`
  return PURCHASE_ACTION_LABELS[i.action]
}

/** Confirm dialog title: "购买套餐「Pro」" / "续费套餐「Pro」" / "升级套餐：Go → Pro". */
export function intentTitle(i: PurchaseIntent): string {
  if (i.action === 'upgrade')
    return `升级套餐：${i.fromPlanName ?? '当前套餐'} → ${i.planName}`
  return `${PURCHASE_ACTION_LABELS[i.action]}套餐「${i.planName}」`
}

function compareAmounts(a: string, b: string): number {
  const d = toNano(a) - toNano(b)
  return d < 0n ? -1 : d > 0n ? 1 : 0
}

/** `available − price` as a decimal string; null when either is not a valid amount. */
export function balanceAfter(available: string | null | undefined, price: string | null | undefined): string | null {
  if (available == null || price == null || !isValidAmount(available, { allowNegative: true }) || !isValidAmount(price))
    return null
  return fromNano(toNano(available) - toNano(price))
}

/** True when the available balance covers the price (contract: `available ≥ price`). */
export function canAfford(available: string | null | undefined, price: string | null | undefined): boolean {
  const after = balanceAfter(available, price)
  return after !== null && amountSign(after) >= 0
}

/** Amount still missing to afford `price` (null when affordable or invalid). */
export function shortfall(available: string | null | undefined, price: string | null | undefined): string | null {
  const after = balanceAfter(available, price)
  if (after === null || amountSign(after) >= 0)
    return null
  return after.replace(/^-/, '')
}

export function purchaseBody(i: PurchaseIntent): PurchaseInput {
  const body: PurchaseInput = { planId: i.planId, expectedPrice: i.price }
  if (i.expectedLimits)
    body.expectedLimits = { ...i.expectedLimits }
  if (i.fromSubscriptionId)
    body.fromSubscriptionId = i.fromSubscriptionId
  return body
}

/** Current price from a `409 price_changed` error (`details.price`), else null. */
export function changedPrice(err: unknown): string | null {
  if (!isApiError(err) || err.code !== 'price_changed')
    return null
  const p = err.details.price
  return typeof p === 'string' && isValidAmount(p) ? p : null
}

/** Friendly message for a failed `POST /api/billing/purchase`. */
export function purchaseErrorMessage(err: unknown, money: MoneyFormatter): string {
  if (!isApiError(err))
    return errorMessage(err)
  switch (err.code) {
    case 'insufficient_balance': {
      const { price, available } = err.details
      if (price && available)
        return `钱包余额不足：需要 ${money(price)}，当前可用 ${money(available)}。请先使用兑换码充值。`
      return PLAN_ERROR_MESSAGES.insufficient_balance!
    }
    case 'price_changed': {
      const p = changedPrice(err)
      return p ? `套餐价格已变为 ${money(p)}，请确认新价格后重试。` : PLAN_ERROR_MESSAGES.price_changed!
    }
    case 'not_found':
      return '套餐或升级来源订阅不存在（可能已被删除或不属于你），请刷新后重试。'
    default:
      return PLAN_ERROR_MESSAGES[err.code] ?? errorMessage(err)
  }
}

/** Success toast: title and description. */
export function purchaseSuccessText(r: PurchaseResult, money: MoneyFormatter): { title: string, description: string } {
  const name = r.subscription.plan.name
  const until = formatDateTime(r.subscription.endsAt)
  const paid = `已扣款 ${money(r.price)}，可用余额 ${money(r.wallet.available)}`
  switch (r.action) {
    case 'renew':
      return { title: '续费成功', description: `套餐「${name}」已续期至 ${until}；${paid}。` }
    case 'upgrade':
      return { title: '升级成功', description: `已升级为「${name}」，新周期从现在起至 ${until}；${paid}。` }
    default:
      return { title: '购买成功', description: `套餐「${name}」已开通，有效期至 ${until}；${paid}。` }
  }
}

/**
 * Plan descriptions (often several lines of rules) are shown in full; only very long
 * ones collapse to a few lines behind a 展开 / 收起 toggle.
 */
export function isLongDescription(d: string): boolean {
  return d.length > 400 || d.split('\n').length > 10
}

/** Whether two model lists share a model ([] = all models). */
export function modelsOverlap(a: string[], b: string[]): boolean {
  if (a.length === 0 || b.length === 0)
    return true
  const set = new Set(a)
  return b.some(m => set.has(m))
}

/**
 * Live subscriptions that keep running next to a new purchase of the intent's
 * plan and cover some of the same models: their limits stack, the one ending
 * first is used first. Only a direct `new` purchase adds such a parallel
 * subscription (renewals extend, upgrades replace their source).
 */
export function parallelSubscriptions(opts: PurchaseOptions | null | undefined, intent: PurchaseIntent | null | undefined): ActiveSubscription[] {
  if (!opts || !intent || intent.action !== 'new')
    return []
  const plan = opts.plans.find(p => p.plan.id === intent.planId)?.plan
  if (!plan)
    return []
  return (opts.subscriptions ?? []).filter(s => modelsOverlap(s.models, plan.models))
}

/** The warning shown before a purchase that adds a parallel subscription, or null. */
export function parallelWarning(subs: ActiveSubscription[], planName: string): string | null {
  if (subs.length === 0)
    return null
  const held = subs.map(s => `「${s.planName}」（至 ${formatDateTime(s.endsAt)}）`).join('、')
  return `你已持有 ${held}。本次购买会另开一份独立的「${planName}」订阅，与现有订阅额度叠加，先到期的先使用；`
    + '它不会延长或替换现有订阅。如需延长现有套餐请对它续费，换到更高档位请使用补差价升级。'
}

/**
 * Upper bound for one fresh term. Each started window can be spent in full,
 * even a partial final one. Weekly advances move existing quota only.
 * No estimate for calendar boundaries or separate model-specific pools.
 */
export function planValue(plan: CatalogPlan): { total: string, ratio: number } | null {
  const term = durationMinutes(plan.duration)
  if (!term || !hasPrice(plan.listPrice))
    return null
  const price = toNano(plan.listPrice)
  let best: bigint | null = null
  for (const r of plan.rules) {
    if (r.meter !== 'charge' || r.models?.length || !hasPrice(r.limit))
      return null
    const limit = toNano(r.limit)
    const w = r.window
    let value = limit
    if (w.kind !== 'lifetime') {
      const minutes = w.kind === 'session' || w.kind === 'rolling'
        ? durationMinutes(w.duration)
        : w.kind === 'period' || w.kind === 'flow' ? durationMinutes(w.every) : null
      if (!minutes)
        return null
      value *= BigInt(Math.ceil(term / minutes))
      if (w.kind === 'flow') {
        if (!w.initial || !isValidAmount(w.initial) || !w.perHour || !isValidAmount(w.perHour))
          return null
        value += toNano(w.initial) - limit + toNano(w.perHour) * BigInt(term) / 60n
      }
    }
    if (best === null || value < best)
      best = value
  }
  if (best === null)
    return null
  return { total: fromNano(best), ratio: Number((best * 10n + price / 2n) / price) / 10 }
}

/** Store cards grouped by plan group, groups in order of first appearance (the cards are price-sorted). */
export function groupCards(cards: PurchaseCard[]): { key: string, label: string, cards: PurchaseCard[] }[] {
  const out: { key: string, label: string, cards: PurchaseCard[] }[] = []
  for (const c of cards) {
    const key = c.option.plan.group?.trim() ?? ''
    let g = out.find(x => x.key === key)
    if (!g) {
      g = { key, label: key || '其他套餐', cards: [] }
      out.push(g)
    }
    g.cards.push(c)
  }
  return out
}
