import type { PlazaHealth, PlazaHealthStats } from './types'
import { formatMs } from './format'

/** Heat levels, worst to best; `min` is the lowest availability of the level. */
export const HEAT_LEVELS = [
  { min: 0, class: 'bg-red-500', label: '低于 50%' },
  { min: 0.5, class: 'bg-orange-500', label: '50%–80%' },
  { min: 0.8, class: 'bg-amber-400', label: '80%–90%' },
  { min: 0.9, class: 'bg-lime-500', label: '90%–97%' },
  { min: 0.97, class: 'bg-green-500', label: '97%–99.5%' },
  { min: 0.995, class: 'bg-green-600', label: '99.5% 以上' },
] as const

/** No request in the bucket: unknown, which is neither good nor bad. */
export const HEAT_EMPTY_CLASS = 'bg-foreground/12'

export function heatClass(availability: number | null | undefined): string {
  if (availability == null)
    return HEAT_EMPTY_CLASS
  return [...HEAT_LEVELS].reverse().find(l => availability >= l.min)?.class ?? HEAT_LEVELS[0].class
}

/** `100%`, `99.8%`; rounds down, so a model with failures never reads 100%. */
export function availabilityText(v: number | null | undefined): string {
  return v == null ? '—' : `${Math.floor(v * 1000 + 1e-9) / 10}%`
}

export function speedText(v: number | null | undefined): string {
  return v == null ? '—' : `${v < 10 ? v.toFixed(1) : Math.round(v)} tok/s`
}

function clock(ms: number): string {
  const d = new Date(ms)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

/** `07:20–07:25` of bucket `i`, in the viewer's time zone. */
export function bucketRange(health: Pick<PlazaHealth, 'from' | 'bucketSeconds'>, i: number): string {
  const start = Date.parse(health.from ?? '') + i * health.bucketSeconds * 1000
  return `${clock(start)}–${clock(start + health.bucketSeconds * 1000)}`
}

/** One line about a bucket. */
export function bucketText(b: PlazaHealthStats | null): string {
  if (!b)
    return '无请求'
  const parts = [`可用 ${availabilityText(b.availability)}`]
  if (b.ttftMs != null)
    parts.push(`首字 ${formatMs(b.ttftMs)}`)
  if (b.tokensPerSecond != null)
    parts.push(speedText(b.tokensPerSecond))
  return parts.join(' · ')
}
