import type { AdjustResetTimeInput, QuotaWindow, ResetCardKind, SubscriptionTarget } from './types'
import { cardMatchesWindow } from './resetCards'

export type ResetMode = 'fixed' | 'earlier' | 'later'
export type OffsetUnit = 'm' | 'h' | 'd'

export function canAdjustReset(w: QuotaWindow, kind: ResetCardKind = 'both'): boolean {
  return w.kind === 'session' && cardMatchesWindow(kind, w)
}

const beijing = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
})

export function resetTimeLabel(iso: string | null): string {
  return iso ? beijing.format(new Date(iso)) : '尚未开始'
}

export interface ResetTimeForm {
  kind: ResetCardKind
  mode: ResetMode
  fixed: string
  includeUnstarted: boolean
  amount: string | number
  unit: OffsetUnit
  note: string
}

export function resetTimeBody(target: SubscriptionTarget, form: ResetTimeForm): AdjustResetTimeInput | null {
  const base = { target, kind: form.kind, note: form.note.trim() }
  if (form.mode === 'fixed') {
    // datetime-local has no timezone. Use Beijing time even on a remote admin's device.
    if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d(?::\d\d)?$/.test(form.fixed))
      return null
    const stamp = Date.parse(`${form.fixed}+08:00`)
    if (!Number.isFinite(stamp))
      return null
    return { ...base, resetAt: new Date(stamp).toISOString(), includeUnstarted: form.includeUnstarted }
  }
  const minutes = Number(form.amount) * { m: 1, h: 60, d: 1440 }[form.unit]
  if (!Number.isInteger(Number(form.amount)) || minutes < 1 || minutes > 366 * 1440)
    return null
  return { ...base, offsetMinutes: form.mode === 'earlier' ? -minutes : minutes }
}
