import { isoDay } from './format'
import i18n, { localized, msg, type MessageKey } from './i18n'

/** A preset period: the last N days up to today, or a calendar month. */
export interface PeriodPreset {
  key: string
  /** The catalog key of its name. */
  label: MessageKey
  range: () => [string, string]
}

const today = () => new Date()
const addDays = (d: Date, n: number) => {
  const x = new Date(d)
  x.setUTCDate(x.getUTCDate() + n)
  return x
}
const lastDays = (n: number) => (): [string, string] => [isoDay(addDays(today(), -(n - 1))), isoDay(today())]
const monthStart = (offset: number) => {
  const d = today()
  return new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + offset, 1))
}

export const periodPresets: PeriodPreset[] = [
  { key: '7', label: msg('period.last7'), range: lastDays(7) },
  { key: '30', label: msg('period.last30'), range: lastDays(30) },
  { key: '90', label: msg('period.last90'), range: lastDays(90) },
  { key: 'this-month', label: msg('period.thisMonth'), range: () => [isoDay(monthStart(0)), isoDay(today())] },
  { key: 'last-month', label: msg('period.lastMonth'), range: () => [isoDay(monthStart(-1)), isoDay(addDays(monthStart(0), -1))] },
  { key: '365', label: msg('period.last365'), range: lastDays(365) },
]

export const defaultPeriod = '30'

/** The URL parameters of the global filters, carried along when moving between pages. */
export const globalFilterParams = ['period', 'from', 'to', 'domain']

const isDay = (s: string | null): s is string => !!s && /^\d{4}-\d{2}-\d{2}$/.test(s)

export interface Period {
  /** A preset key, or 'custom' for a from/to range. */
  key: string
  from: string
  to: string
  /** The name in the current language. */
  label: string
}

/**
 * parsePeriod reads the period from the URL: `period` names a preset, `from` and `to` a custom range.
 * `days=N`, used by older links, still selects the last N days.
 */
export function parsePeriod(params: URLSearchParams, fallback = defaultPeriod): Period {
  const from = params.get('from')
  const to = params.get('to')
  if (isDay(from) && isDay(to) && from <= to) return { key: 'custom', from, to, label: rangeLabel(from, to) }
  const key = params.get('period') ?? params.get('days') ?? fallback
  const preset = periodPresets.find((p) => p.key === key)
  if (preset) {
    const [f, t] = preset.range()
    return { key: preset.key, from: f, to: t, label: i18n.t(preset.label) }
  }
  const days = Number(key)
  if (Number.isInteger(days) && days > 0 && days <= 1100) {
    const [f, t] = lastDays(days)()
    return { key: String(days), from: f, to: t, label: i18n.t('period.lastDays', { days }) }
  }
  return parsePeriod(new URLSearchParams())
}

/** previousRange returns the period of the same length that ends the day before from. */
export function previousRange(from: string, to: string): [string, string] {
  const f = new Date(`${from}T00:00:00Z`)
  const days = Math.round((new Date(`${to}T00:00:00Z`).getTime() - f.getTime()) / 86_400_000) + 1
  return [isoDay(addDays(f, -days)), isoDay(addDays(f, -1))]
}

/** periodDays counts the days of a period, both ends included. */
export const periodDays = (from: string, to: string) =>
  Math.round((new Date(`${to}T00:00:00Z`).getTime() - new Date(`${from}T00:00:00Z`).getTime()) / 86_400_000) + 1

const dayFmt = localized((l) => new Intl.DateTimeFormat(l, { month: 'short', day: 'numeric', timeZone: 'UTC' }))
const dayYearFmt = localized((l) => new Intl.DateTimeFormat(l, { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }))

/** rangeLabel shows a custom range compactly, with the year once when both days share it. */
export function rangeLabel(from: string, to: string): string {
  const f = new Date(`${from}T00:00:00Z`)
  const t = new Date(`${to}T00:00:00Z`)
  if (from === to) return dayYearFmt().format(f)
  const sameYear = f.getUTCFullYear() === t.getUTCFullYear()
  return `${(sameYear ? dayFmt() : dayYearFmt()).format(f)} – ${dayYearFmt().format(t)}`
}
