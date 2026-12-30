// Wall-clock text used by the date pickers: `YYYY-MM-DD` or `YYYY-MM-DDTHH:mm[:ss]`.
// Same text as the native inputs produced, so forms keep their own time zone handling.
import type { CalendarDate, DateValue } from '@internationalized/date'
import { parseDate } from '@internationalized/date'

export function dateOf(text: string | null | undefined): CalendarDate | undefined {
  const m = /^\d{4}-\d{2}-\d{2}/.exec(text ?? '')
  if (!m)
    return undefined
  try {
    return parseDate(m[0])
  }
  catch {
    return undefined
  }
}

export function timeOf(text: string | null | undefined): string {
  return /T(\d{2}:\d{2}(?::\d{2})?)/.exec(text ?? '')?.[1] ?? ''
}

/**
 * The text after picking `date`: keeps the time already set, else `fallback`. A day that
 * holds the minimum starts at the minimum, so picking "today" is never already invalid.
 */
export function withDate(date: DateValue, text: string, fallback: string, min?: string): string {
  const day = date.toString().slice(0, 10)
  const next = `${day}T${timeOf(text) || fallback}`
  return min && min.startsWith(day) && next < min ? min : next
}

/** The wall clock at `at`, `YYYY-MM-DDTHH:mm:ss`, in `timeZone` or the browser's zone. */
export function clockText(at: Date, timeZone?: string): string {
  return at.toLocaleString('sv-SE', { timeZone }).replace(' ', 'T')
}

/** `2026/12/30 09:24` for display. */
export function dateTimeLabel(text: string): string {
  return text.replace(/-/g, '/').replace('T', ' ')
}
