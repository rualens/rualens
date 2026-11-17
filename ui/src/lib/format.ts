import type { Tone } from '../components/ui'
import i18n, { localized } from './i18n'

const numberFmt = localized((l) => new Intl.NumberFormat(l))
const compactFmt = localized((l) => new Intl.NumberFormat(l, { notation: 'compact', maximumFractionDigits: 1 }))
const percentFmt = localized(() => new Map<number, Intl.NumberFormat>())
const decimalFmt = localized(() => new Map<number, Intl.NumberFormat>())
const dateFmt = localized((l) => new Intl.DateTimeFormat(l, { dateStyle: 'medium', timeZone: 'UTC' }))
const dateTimeFmt = localized((l) => new Intl.DateTimeFormat(l, { dateStyle: 'medium', timeStyle: 'short' }))
const dateTimeUTCFmt = localized((l) => new Intl.DateTimeFormat(l, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }))
const relativeFmt = localized((l) => new Intl.RelativeTimeFormat(l, { numeric: 'auto' }))
const listFmt = localized((l) => new Intl.ListFormat(l, { type: 'conjunction' }))

/** cached returns the formatter of a digit count from a per-language cache, making it once. */
function cached(cache: Map<number, Intl.NumberFormat>, digits: number, options: Intl.NumberFormatOptions) {
  let f = cache.get(digits)
  if (!f) {
    f = new Intl.NumberFormat(i18n.language, { ...options, minimumFractionDigits: digits, maximumFractionDigits: digits })
    cache.set(digits, f)
  }
  return f
}

export const fmtNumber = (n: number) => numberFmt().format(n)

export const fmtCompact = (n: number) => (n < 10000 ? numberFmt().format(n) : compactFmt().format(n))

/** fmtDecimal formats a number with a fixed number of decimals, e.g. a rate in points. */
export const fmtDecimal = (n: number, digits = 1) => cached(decimalFmt(), digits, {}).format(n)

/** Formats part/total as a percentage, or an en dash when total is zero. */
export function fmtPercent(part: number, total: number, digits = 1): string {
  if (!total) return '–'
  return cached(percentFmt(), digits, { style: 'percent' }).format(part / total)
}

/** fmtRate formats a percentage given in 0–100, as the API reports pass rates. */
export const fmtRate = (pct: number, digits = 1) => cached(percentFmt(), digits, { style: 'percent' }).format(pct / 100)

export const ratio = (part: number, total: number) => (total ? part / total : 0)

/** Formats a date in UTC: report periods are defined in UTC. */
export const fmtDate = (s: string | null | undefined) => (s ? dateFmt().format(new Date(s)) : '–')

export const fmtDateTime = (s: string | null | undefined) => (s ? dateTimeFmt().format(new Date(s)) : '–')

/** Formats a timestamp in UTC, labelled as such (report periods). */
export const fmtDateTimeUTC = (s: string | null | undefined) =>
  s ? i18n.t('format.utc', { time: dateTimeUTCFmt().format(new Date(s)) }) : '–'

export function fmtRelative(s: string | null | undefined): string {
  if (!s) return i18n.t('format.never')
  const diff = (Date.now() - new Date(s).getTime()) / 1000
  const rtf = relativeFmt()
  const abs = Math.abs(diff)
  if (abs < 60) return rtf.format(-Math.round(diff), 'second')
  if (abs < 3600) return rtf.format(-Math.round(diff / 60), 'minute')
  if (abs < 86400) return rtf.format(-Math.round(diff / 3600), 'hour')
  return rtf.format(-Math.round(diff / 86400), 'day')
}

/** fmtDay formats a YYYY-MM-DD day as a short month and day, e.g. on chart axes. */
/** fmtList joins items as a sentence does, e.g. "a, b and c". */
export const fmtList = (items: string[]) => listFmt().format(items)

export const fmtDay = (day: string) => dayFmt().format(new Date(`${day}T00:00:00Z`))
const dayFmt = localized((l) => new Intl.DateTimeFormat(l, { month: 'short', day: 'numeric', timeZone: 'UTC' }))

/** Returns a YYYY-MM-DD string for a date in UTC. */
export const isoDay = (d: Date) => d.toISOString().slice(0, 10)

export function daysAgo(n: number): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() - n)
  return isoDay(d)
}

/** Tone for a DMARC policy: reject protects fully, none only monitors. */
export function policyTone(p: string): Tone {
  return p === 'reject' ? 'good' : p === 'quarantine' ? 'info' : 'warning'
}

/** Tone for the severity of a DNS finding. */
export const severityTone: Record<string, Tone> = { error: 'critical', warning: 'warning', info: 'info' }

/** meterTone colors a pass rate (0–1) the same way everywhere: ≥90% good, ≥70% warning, otherwise critical. */
export function meterTone(rate: number): 'good' | 'warning' | 'critical' {
  return rate >= 0.9 ? 'good' : rate >= 0.7 ? 'warning' : 'critical'
}
