import type { Tone } from '../components/ui'

const numberFmt = new Intl.NumberFormat()
const compactFmt = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 })
const dateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' })
const dateTimeFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })
const dateTimeUTCFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' })

export const fmtNumber = (n: number) => numberFmt.format(n)

export const fmtCompact = (n: number) => (n < 10000 ? numberFmt.format(n) : compactFmt.format(n))

/** Formats part/total as a percentage, or an en dash when total is zero. */
export function fmtPercent(part: number, total: number, digits = 1): string {
  if (!total) return '–'
  return `${((part / total) * 100).toFixed(digits)}%`
}

export const ratio = (part: number, total: number) => (total ? part / total : 0)

/** Formats a date in UTC: report periods are defined in UTC. */
export const fmtDate = (s: string | null | undefined) => (s ? dateFmt.format(new Date(s)) : '–')

export const fmtDateTime = (s: string | null | undefined) => (s ? dateTimeFmt.format(new Date(s)) : '–')

/** Formats a timestamp in UTC, labelled as such (report periods). */
export const fmtDateTimeUTC = (s: string | null | undefined) => (s ? `${dateTimeUTCFmt.format(new Date(s))} UTC` : '–')

export function fmtRelative(s: string | null | undefined): string {
  if (!s) return 'never'
  const diff = (Date.now() - new Date(s).getTime()) / 1000
  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })
  const abs = Math.abs(diff)
  if (abs < 60) return rtf.format(-Math.round(diff), 'second')
  if (abs < 3600) return rtf.format(-Math.round(diff / 60), 'minute')
  if (abs < 86400) return rtf.format(-Math.round(diff / 3600), 'hour')
  return rtf.format(-Math.round(diff / 86400), 'day')
}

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
