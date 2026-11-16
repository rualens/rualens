import clsx from 'clsx'
import { CalendarDays, Check, ChevronDown, ChevronLeft, ChevronRight, Globe, Layers, Search } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { periodPresets, rangeLabel } from '../lib/filters'
import { isoDay } from '../lib/format'
import { useDomains, useFilters, useOrg } from '../lib/hooks'
import { localized } from '../lib/i18n'
import { Button, Input } from './ui'
import { Checkbox } from './ui/checkbox'
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover'

/** Filters renders the period and domain pills shared by list and chart views. */
export function Filters({ domains = true }: { domains?: boolean }) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      {domains && <DomainFilter />}
      <PeriodFilter />
    </div>
  )
}

function Pill({ icon, children, ...props }: { icon: ReactNode; children: ReactNode } & React.ComponentProps<'button'>) {
  return (
    <button
      type="button"
      {...props}
      className="inline-flex h-9 max-w-full items-center gap-1.5 rounded-full border border-line-strong bg-surface px-3 text-[13px] font-medium whitespace-nowrap hover:bg-surface-2 pointer-coarse:h-11 [&_svg]:size-4 [&_svg]:shrink-0"
    >
      {icon}
      <span className="min-w-0 truncate">{children}</span>
      <ChevronDown className="text-ink-3" aria-hidden />
    </button>
  )
}

/** DomainFilter picks one or more domains; none selected means all of them. */
export function DomainFilter() {
  const { t } = useTranslation()
  const f = useFilters()
  const domains = useDomains()
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const list = (domains.data ?? []).filter((d) => d.name.toLowerCase().includes(q.trim().toLowerCase()))
  const selected = new Set(f.domainIds)
  const names = new Map((domains.data ?? []).map((d) => [d.id, d.name]))
  const label =
    selected.size === 0
      ? t('filters.allDomains')
      : selected.size === 1
        ? (names.get(f.domainIds[0]) ?? t('filters.domainCount', { count: 1 }))
        : t('filters.domainCount', { count: selected.size })
  const toggle = (id: string) => {
    const next = new Set(selected)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    f.update({ domains: [...next] })
  }
  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        setQ('')
      }}
    >
      <PopoverTrigger asChild>
        <Pill icon={<Globe aria-hidden />} data-filter="domains" aria-label={t('filters.domainsLabel', { value: label })}>
          {label}
        </Pill>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 p-1.5">
        {(domains.data?.length ?? 0) > 6 && (
          <div className="relative mb-1.5">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-ink-3" aria-hidden />
            <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('filters.filterDomains')} aria-label={t('filters.filterDomains')} className="pl-8" autoFocus />
          </div>
        )}
        <button
          type="button"
          onClick={() => f.update({ domains: [] })}
          className="flex h-8.5 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-sm hover:bg-surface-2 pointer-coarse:h-11"
        >
          <Layers className="size-4 text-ink-2" aria-hidden />
          <span className="flex-1">{t('filters.allDomains')}</span>
          {selected.size === 0 && <Check className="size-4" aria-hidden />}
        </button>
        <div className="-mx-1.5 my-1.5 h-px bg-line" />
        <div className="max-h-72 overflow-y-auto">
          {list.map((d) => (
            <label
              key={d.id}
              className="flex h-8.5 cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-sm hover:bg-surface-2 pointer-coarse:h-11"
            >
              <Checkbox checked={selected.has(d.id)} onCheckedChange={() => toggle(d.id)} />
              <span className="min-w-0 flex-1 truncate">{d.name}</span>
              {d.messages_30d > 0 && <span className="num text-[11.5px] text-ink-3">{d.messages_30d}</span>}
            </label>
          ))}
          {list.length === 0 && <p className="px-2.5 py-3 text-sm text-ink-3">{t('filters.noMatchingDomains')}</p>}
        </div>
      </PopoverContent>
    </Popover>
  )
}

/** PeriodFilter picks a preset period or a custom range on a calendar. */
export function PeriodFilter() {
  const { t } = useTranslation()
  const f = useFilters()
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Pill icon={<CalendarDays aria-hidden />} data-filter="period" aria-label={t('filters.periodLabel', { value: f.period.label })}>
          {f.period.label}
        </Pill>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(430px,calc(100vw-1rem))] p-1.5">
        {open && <PeriodPicker from={f.from} to={f.to} current={f.period.key} onDone={() => setOpen(false)} />}
      </PopoverContent>
    </Popover>
  )
}

function PeriodPicker({ from, to, current, onDone }: { from: string; to: string; current: string; onDone: () => void }) {
  const { t } = useTranslation()
  const f = useFilters()
  const [range, setRange] = useState<[string, string | null]>([from, to])
  const [month, setMonth] = useState(() => to.slice(0, 7))
  const [max] = useState(() => isoDay(new Date()))
  const pick = (day: string) => {
    const [a, b] = range
    if (b === null && day >= a) setRange([a, day])
    else setRange([day, null])
  }
  return (
    <div className="grid gap-1.5 sm:grid-cols-[140px_minmax(0,1fr)]">
      <div className="flex flex-wrap gap-1 sm:flex-col sm:flex-nowrap">
        {periodPresets.map((p) => (
          <button
            key={p.key}
            type="button"
            onClick={() => {
              f.update({ period: p.key })
              onDone()
            }}
            className={clsx(
              'flex h-8 items-center gap-2 rounded-md px-2.5 text-left text-[13px] whitespace-nowrap hover:bg-surface-2 pointer-coarse:h-10',
              'max-sm:border max-sm:border-line',
              p.key === current && 'bg-surface-2 font-medium',
            )}
          >
            <span className="flex-1">{t(p.label)}</span>
            {p.key === current && <Check className="size-3.5 max-sm:hidden" aria-hidden />}
          </button>
        ))}
      </div>
      <div className="min-w-0">
        <Calendar month={month} onMonth={setMonth} range={range} max={max} onPick={pick} />
        <div className="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-line px-1 pt-2">
          <span className="num text-xs text-ink-3">{range[1] ? rangeLabel(range[0], range[1]) : t('filters.pickLastDay')}</span>
          <span className="flex gap-1.5">
            <Button size="sm" variant="ghost" onClick={onDone}>
              {t('common.cancel')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={!range[1]}
              onClick={() => {
                if (range[1]) f.update({ from: range[0], to: range[1] })
                onDone()
              }}
            >
              {t('common.apply')}
            </Button>
          </span>
        </div>
      </div>
    </div>
  )
}

const monthFmt = localized((l) => new Intl.DateTimeFormat(l, { month: 'long', year: 'numeric', timeZone: 'UTC' }))
const weekdayFmt = localized((l) => new Intl.DateTimeFormat(l, { weekday: 'narrow', timeZone: 'UTC' }))

/** Calendar shows one month, from the organization's first day of the week, and highlights the selected range. */
function Calendar({
  month,
  onMonth,
  range,
  max,
  onPick,
}: {
  month: string
  onMonth: (m: string) => void
  range: [string, string | null]
  max: string
  onPick: (day: string) => void
}) {
  const { t } = useTranslation()
  const [y, m] = month.split('-').map(Number)
  const first = new Date(Date.UTC(y, m - 1, 1))
  // Days to go back from the 1st to the first day of the week: Sunday is 0, Monday 1.
  const weekStart = useOrg().org?.week_start === 'sunday' ? 0 : 1
  const shift = (n: number) => onMonth(isoDay(new Date(Date.UTC(y, m - 1 + n, 1))).slice(0, 7))
  const days = useMemo(() => {
    const start = new Date(Date.UTC(y, m - 1, 1))
    start.setUTCDate(1 - ((start.getUTCDay() - weekStart + 7) % 7))
    return Array.from({ length: 42 }, (_, i) => {
      const d = new Date(start)
      d.setUTCDate(start.getUTCDate() + i)
      return d
    })
  }, [y, m, weekStart])
  const [a, b] = range
  const end = b ?? a
  return (
    <div className="px-1">
      <div className="mb-1 flex items-center justify-between">
        <button type="button" onClick={() => shift(-1)} aria-label={t('filters.previousMonth')} className="grid size-8 place-items-center rounded-md text-ink-3 hover:bg-surface-2 hover:text-ink">
          <ChevronLeft className="size-4" />
        </button>
        <span className="text-[13px] font-medium">{monthFmt().format(first)}</span>
        <button
          type="button"
          onClick={() => shift(1)}
          disabled={month >= max.slice(0, 7)}
          aria-label={t('filters.nextMonth')}
          className="grid size-8 place-items-center rounded-md text-ink-3 hover:bg-surface-2 hover:text-ink disabled:opacity-30"
        >
          <ChevronRight className="size-4" />
        </button>
      </div>
      <div className="num grid grid-cols-7 text-center text-xs" role="grid" aria-label={monthFmt().format(first)}>
        {days.slice(0, 7).map((d) => (
          <span key={d.toISOString()} className="grid h-6 place-items-center font-sans text-[11px] text-ink-3" aria-hidden>
            {weekdayFmt().format(d)}
          </span>
        ))}
        {days.map((d) => {
          const day = isoDay(d)
          const out = d.getUTCMonth() !== m - 1
          const inRange = day >= a && day <= end
          const edge = day === a || day === end
          return (
            <button
              key={day}
              type="button"
              disabled={day > max}
              onClick={() => onPick(day)}
              aria-pressed={inRange}
              aria-label={day}
              className={clsx(
                'h-8 disabled:opacity-25',
                edge ? 'rounded-md bg-ink text-accent-ink' : inRange ? 'bg-surface-2' : 'rounded-md hover:bg-surface-2',
                out && !inRange && 'text-ink-3/60',
              )}
            >
              {d.getUTCDate()}
            </button>
          )
        })}
      </div>
    </div>
  )
}
