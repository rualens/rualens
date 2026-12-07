import clsx from 'clsx'
import {
  AlertCircle,
  AlertTriangle,
  ArrowDownRight,
  ArrowLeft,
  ArrowUpRight,
  CheckCircle2,
  ChevronRight,
  ExternalLink,
  House,
  Info,
  Loader2,
  MoreHorizontal,
  XCircle,
} from 'lucide-react'
import { useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'

import { errorMessage } from '../../lib/errors'
import { fmtDecimal, fmtNumber, fmtRate, meterTone } from '../../lib/format'
import { docsPage } from '../../lib/nav'
import { useOnNavigate } from '../../lib/navigation'
import { cn } from '../../lib/utils'
import { ButtonBase } from './button'
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader } from './dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from './dropdown-menu'
import { Skeleton } from './skeleton'

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'destructive'

export function Button({
  variant = 'secondary',
  size = 'md',
  loading,
  disabled,
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant; size?: 'sm' | 'md' | 'icon'; loading?: boolean }) {
  return (
    <ButtonBase {...props} variant={variant} size={size} disabled={disabled || loading}>
      {loading && <Loader2 className="size-4 animate-spin" aria-hidden />}
      {children}
    </ButtonBase>
  )
}

/** DocsLink opens a page of the documentation site, such as '/api/tokens/', in a new tab. */
export function DocsLink({ path, children }: { path: string; children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <a
      href={docsPage(path)}
      target="_blank"
      rel="noreferrer noopener"
      className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
    >
      {children}
      <ExternalLink className="ml-0.5 inline size-3 align-[-1px]" aria-hidden />
      <span className="sr-only"> ({t('common.newTab')})</span>
    </a>
  )
}

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <section className={clsx('min-w-0 rounded-lg bg-surface', className)}>{children}</section>
}

export function CardHeader({ title, description, actions }: { title: ReactNode; description?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 px-5 pt-4 pb-3">
      <div className="min-w-0">
        <h2 className="text-[15px] font-medium">{title}</h2>
        {description && <p className="mt-0.5 text-[13px] text-ink-3">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  )
}

/** A breadcrumb level; the last one is the current page and has no link. */
export interface Crumb {
  label: string
  to?: string
}

/** An action shown as a ghost button, or in the overflow menu on phones. */
export interface SecondaryAction {
  label: string
  icon: ReactNode
  onSelect: () => void
  loading?: boolean
}

/**
 * PageHeader shows the title, description and actions of a page. Detail pages pass a breadcrumb
 * (section → detail → tab), shown after a home link; on phones it shrinks to a back link to the parent.
 * The primary actions stay visible; secondary ones move into an overflow menu on phones.
 */
export function PageHeader({
  title,
  description,
  actions,
  secondary,
  breadcrumb,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  secondary?: SecondaryAction[]
  breadcrumb?: Crumb[]
}) {
  const { t } = useTranslation()
  const { orgId } = useParams()
  const home = `/o/${orgId}`
  const parent = breadcrumb && breadcrumb.length > 1 ? breadcrumb[breadcrumb.length - 2] : undefined
  return (
    <header className="mb-3 flex flex-wrap items-end justify-between gap-x-5 gap-y-3 px-1 pt-1.5">
      <div className="flex min-w-0 flex-col gap-1.5">
        {breadcrumb && breadcrumb.length > 1 && (
          <nav aria-label={t('common.breadcrumb')} className="text-[13px] text-ink-3">
            <Link to={parent?.to ?? home} className="inline-flex items-center gap-1.5 hover:text-ink sm:hidden">
              <ArrowLeft className="size-4" aria-hidden />
              {parent?.label}
            </Link>
            <ol className="hidden flex-wrap items-center gap-1 sm:flex">
              <li className="inline-flex">
                <Link to={home} aria-label={t('nav.dashboard')} className="inline-flex hover:text-ink">
                  <House className="size-3.5" aria-hidden />
                </Link>
              </li>
              {breadcrumb.map((c, i) => (
                <li key={i} className="inline-flex min-w-0 items-center gap-1">
                  <ChevronRight className="size-3.5 shrink-0 opacity-70" aria-hidden />
                  {i === breadcrumb.length - 1 ? (
                    <span aria-current="page" className="max-w-[36ch] truncate text-ink-2">
                      {c.label}
                    </span>
                  ) : c.to ? (
                    <Link to={c.to} className="max-w-[36ch] truncate hover:text-ink">
                      {c.label}
                    </Link>
                  ) : (
                    <span className="truncate">{c.label}</span>
                  )}
                </li>
              ))}
            </ol>
          </nav>
        )}
        <h1 className="flex min-w-0 flex-wrap items-center gap-2.5 text-2xl leading-tight font-medium tracking-tight [overflow-wrap:anywhere] sm:text-[28px]">
          {title}
        </h1>
        {description && <div className="max-w-[70ch] text-sm text-ink-2">{description}</div>}
      </div>
      {(actions || secondary?.length) && (
        <div className="flex max-w-full flex-wrap items-center justify-end gap-2 max-sm:w-full max-sm:justify-between">
          {secondary?.map((a) => (
            <Button key={a.label} variant="ghost" loading={a.loading} onClick={a.onSelect} className="max-sm:hidden">
              {!a.loading && a.icon}
              {a.label}
            </Button>
          ))}
          {actions}
          {!!secondary?.length && (
            <span className="sm:hidden">
              <Dropdown
                label={t('common.moreActions')}
                align="end"
                triggerClassName="size-11 justify-center rounded-md border border-line-strong bg-surface"
                trigger={<MoreHorizontal className="size-4" aria-hidden />}
              >
                {() =>
                  secondary.map((a) => (
                    <MenuItem key={a.label} icon={a.icon} onClick={a.onSelect}>
                      {a.label}
                    </MenuItem>
                  ))
                }
              </Dropdown>
            </span>
          )}
        </div>
      )}
    </header>
  )
}

export function Input({ className, ...props }: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      {...props}
      className={cn(
        'h-9 w-full rounded-md border border-line-strong bg-surface px-3 text-sm text-ink placeholder:text-ink-3 pointer-coarse:h-11',
        'focus:border-ink focus:outline-none disabled:opacity-60',
        className,
      )}
    />
  )
}

export function Select({ className, children, ...props }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      {...props}
      className={cn(
        'h-9 rounded-md border border-line-strong bg-surface px-2.5 text-sm text-ink focus:border-ink focus:outline-none pointer-coarse:h-11',
        className,
      )}
    >
      {children}
    </select>
  )
}

export function Field({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="block">
      <span className="mb-1 block text-xs font-medium text-ink-2">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-xs text-ink-3">{hint}</span>}
    </label>
  )
}

/** Spinner shows placeholder lines while content loads; the label is for screen readers. */
export function Spinner({ label }: { label?: string }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-2.5 px-5 py-6" role="status">
      <span className="sr-only">{label ?? t('common.loading')}</span>
      <Skeleton className="h-4 w-2/5" />
      <Skeleton className="h-4 w-4/5" />
      <Skeleton className="h-4 w-3/5" />
    </div>
  )
}

export function EmptyState({ icon, title, children, action }: { icon?: ReactNode; title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center px-6 py-12 text-center">
      {icon && <div className="mb-3 grid size-10 place-items-center rounded-lg bg-surface-2 text-ink-2 [&_svg]:size-5">{icon}</div>}
      <p className="text-sm font-medium">{title}</p>
      {children && <div className="mt-1 max-w-md text-sm text-ink-2">{children}</div>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  )
}

export function ErrorBox({ error }: { error: unknown }) {
  const { t } = useTranslation()
  return (
    <div role="alert" className="flex items-start gap-2 rounded-md bg-critical-soft p-3 text-sm">
      <XCircle className="mt-0.5 size-4 shrink-0 text-critical" aria-hidden />
      <span>
        <span className="font-medium text-critical-ink">{t('errors.prefix')} </span>
        {errorMessage(error)}
      </span>
    </div>
  )
}

export type Tone = 'neutral' | 'good' | 'notice' | 'warning' | 'critical' | 'info'

const toneIcon = {
  good: CheckCircle2,
  notice: AlertCircle,
  warning: AlertTriangle,
  critical: XCircle,
  info: Info,
}

/** Badge is a status pill: it pairs status colors with an icon so meaning never relies on color alone. */
export function Badge({ tone = 'neutral', children, icon = true }: { tone?: Tone; children: ReactNode; icon?: boolean }) {
  const Icon = tone === 'neutral' ? null : toneIcon[tone]
  return (
    <span
      className={clsx(
        'inline-flex h-5.5 items-center gap-1 rounded-full px-2 text-xs font-medium whitespace-nowrap [&_svg]:size-3.5',
        (tone === 'neutral' || tone === 'info') && 'bg-surface-2 text-ink-2',
        tone === 'good' && 'bg-good-soft text-good-ink',
        tone === 'notice' && 'bg-notice-soft text-notice-ink',
        tone === 'warning' && 'bg-warning-soft text-warning-ink',
        tone === 'critical' && 'bg-critical-soft text-critical-ink',
      )}
    >
      {Icon && icon && <Icon aria-hidden />}
      {children}
    </span>
  )
}

/**
 * Delta shows a change against the previous period; green or red depends on which direction is good,
 * and neutral changes, neither good nor bad, stay grey.
 */
export function Delta({
  value,
  unit = '%',
  goodWhenUp = true,
  neutral,
}: {
  value: number
  unit?: '%' | 'pt'
  goodWhenUp?: boolean
  neutral?: boolean
}) {
  const { t } = useTranslation()
  if (!Number.isFinite(value)) return null
  const flat = Math.abs(value) < 0.05
  const good = flat || neutral ? null : value > 0 === goodWhenUp
  const Icon = value > 0 ? ArrowUpRight : ArrowDownRight
  return (
    <span
      className={clsx(
        'num inline-flex h-5 items-center gap-0.5 rounded-full px-1.5 text-[11.5px] font-medium',
        good === null && 'bg-surface-2 text-ink-3',
        good === true && 'bg-good-soft text-good-ink',
        good === false && 'bg-critical-soft text-critical-ink',
      )}
    >
      {!flat && <Icon className="size-3" aria-hidden />}
      {flat ? '' : value > 0 ? '+' : '−'}
      {unit === 'pt' ? t('format.points', { value: fmtDecimal(Math.abs(value)) }) : fmtRate(Math.abs(value))}
    </span>
  )
}

/** Sparkline draws a small trend line; gaps (null) break the line. */
export function Sparkline({ values, className }: { values: (number | null)[]; className?: string }) {
  const nums = values.filter((v): v is number => v != null)
  if (nums.length < 2) return <span className={clsx('inline-block h-6 w-20', className)} />
  const min = Math.min(...nums), max = Math.max(...nums), span = max - min || 1
  const x = (i: number) => (i / (values.length - 1)) * 100
  const y = (v: number) => 22 - ((v - min) / span) * 20
  let d = ''
  values.forEach((v, i) => {
    if (v == null) return
    d += `${i > 0 && values[i - 1] != null ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`
  })
  return (
    <svg viewBox="0 0 100 24" preserveAspectRatio="none" className={clsx('h-6 w-20 text-brand', className)} aria-hidden>
      <path d={d} fill="none" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  )
}

/** Segmented picks one of a few options, such as the metric a chart shows. */
export function Segmented<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string
  /** A count, when given, follows the label in grey. */
  options: { value: T; label: ReactNode; count?: number }[]
  value: T
  onChange: (v: T) => void
}) {
  return (
    <div role="radiogroup" aria-label={label} className="inline-flex max-w-full gap-0.5 overflow-x-auto rounded-lg border border-line bg-surface-2 p-[3px]">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          onClick={() => onChange(o.value)}
          className={clsx(
            'h-7 shrink-0 rounded-lg px-[11px] text-[13px] whitespace-nowrap focus-visible:outline-2 focus-visible:outline-accent pointer-coarse:h-9',
            o.value === value ? 'bg-surface font-medium text-ink shadow-xs' : 'text-ink-2 hover:text-ink',
          )}
        >
          {o.label}
          {o.count !== undefined && <span className="num ml-1.5 text-[11.5px] font-normal text-ink-3">{fmtNumber(o.count)}</span>}
        </button>
      ))}
    </div>
  )
}

/** Kpi is a headline figure. A tone colors only the number, for outcome KPIs; volume KPIs stay neutral. */
export function Kpi({
  label,
  value,
  caption,
  delta,
  tone,
}: {
  label: string
  value: ReactNode
  caption?: ReactNode
  delta?: ReactNode
  tone?: 'good' | 'warning' | 'critical'
}) {
  return (
    <div className="min-w-0 rounded-lg bg-surface px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-[13px] text-ink-2">
        <span className="min-w-0">{label}</span>
        {delta}
      </div>
      <div
        className={clsx(
          'num mt-2 text-[26px] leading-tight font-medium',
          tone === 'good' && 'text-good-ink',
          tone === 'warning' && 'text-warning-ink',
          tone === 'critical' && 'text-critical-ink',
        )}
      >
        {value}
      </div>
      {caption && <div className="mt-1 truncate text-xs text-ink-3">{caption}</div>}
    </div>
  )
}

/**
 * CountBadge is a small counter, e.g. of open alerts; it sits next to an icon or label that says what it counts.
 * label is its accessible name, such as "3 open alerts".
 */
export function CountBadge({ count, label, className }: { count: number; label?: string; className?: string }) {
  return (
    <span
      className={clsx(
        'num inline-grid h-4.5 min-w-4.5 place-items-center rounded-full bg-critical px-1 text-[11px] leading-none font-semibold text-white',
        className,
      )}
      aria-label={label}
    >
      {count > 99 ? '99+' : count}
    </span>
  )
}

/** AttentionMark flags an item that needs a look, with the tone's icon so its color is never alone. */
export function AttentionMark({ tone, label, className }: { tone: 'warning' | 'critical'; label: string; className?: string }) {
  const Icon = toneIcon[tone]
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className={clsx(
        'inline-grid size-4.5 shrink-0 place-items-center rounded-full',
        tone === 'critical' ? 'bg-critical text-white' : 'bg-warning-soft text-warning-ink',
        className,
      )}
    >
      <Icon className="size-3" aria-hidden />
    </span>
  )
}

export function PassFail({ pass, label }: { pass: boolean; label?: string }) {
  const { t } = useTranslation()
  return <Badge tone={pass ? 'good' : 'critical'}>{label ?? (pass ? t('result.pass') : t('result.fail'))}</Badge>
}

export function Table({ children }: { children: ReactNode }) {
  return (
    <div className="scroll-table">
      <table className="w-full text-left text-sm [&_tbody>tr:last-child>td]:border-b-0">{children}</table>
    </div>
  )
}

export function Th({ children, className }: { children?: ReactNode; className?: string }) {
  return (
    <th className={clsx('border-b border-line px-5 py-2.5 text-xs font-normal whitespace-nowrap text-ink-3', className)}>
      {children}
    </th>
  )
}

export function Td({
  children,
  className,
  colSpan,
  title,
}: {
  children?: ReactNode
  className?: string
  colSpan?: number
  title?: string
}) {
  return (
    <td colSpan={colSpan} title={title} className={clsx('border-b border-line px-5 py-3 align-middle', className)}>
      {children}
    </td>
  )
}

const pageSizes = [25, 50, 100]

/** Pagination pages through a server list; with onLimitChange it also offers a page size. */
export function Pagination({
  offset,
  limit,
  total,
  onChange,
  onLimitChange,
}: {
  offset: number
  limit: number
  total: number
  onChange: (offset: number) => void
  onLimitChange?: (limit: number) => void
}) {
  const { t } = useTranslation()
  if (total <= (onLimitChange ? pageSizes[0] : limit)) return null
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-5 py-3 text-[12.5px] text-ink-3">
      <span className="num">{t('pagination.range', { from: offset + 1, to: Math.min(offset + limit, total), total })}</span>
      <div className="flex items-center gap-2">
        {onLimitChange && (
          <label className="flex items-center gap-1.5">
            <span className="max-sm:sr-only">{t('pagination.rows')}</span>
            <Select value={limit} onChange={(e) => onLimitChange(Number(e.target.value))} className="h-8">
              {pageSizes.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </Select>
          </label>
        )}
        <Button size="sm" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - limit))}>
          {t('pagination.previous')}
        </Button>
        <Button size="sm" disabled={offset + limit >= total} onClick={() => onChange(offset + limit)}>
          {t('pagination.next')}
        </Button>
      </div>
    </div>
  )
}

/** Modal is a dialog with a title, a scrolling body and an optional footer; a full-height sheet on phones. */
export function Modal({
  open,
  title,
  description,
  onClose,
  children,
  footer,
  wide,
  closeOnNavigate = true,
}: {
  open: boolean
  title: string
  description?: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  wide?: 'md' | 'lg' | 'xl'
  /** False for dialogs driven by a URL parameter, which the navigation itself opens and closes. */
  closeOnNavigate?: boolean
}) {
  useOnNavigate(() => closeOnNavigate && open && onClose())
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent wide={wide}>
        <DialogHeader title={title} description={description} />
        <DialogBody>{children}</DialogBody>
        {footer && <DialogFooter>{footer}</DialogFooter>}
      </DialogContent>
    </Dialog>
  )
}

/** RateBar is a meter for a share (0–1). Pass rates are colored by threshold; neutral shares stay grey. */
export function RateBar({ value, label, neutral }: { value: number; label: string; neutral?: boolean }) {
  const tone = neutral ? 'neutral' : meterTone(value)
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-20 overflow-hidden rounded-full bg-surface-2">
        <div
          className={clsx(
            'h-full rounded-full',
            tone === 'neutral' && 'bg-ink-3',
            tone === 'good' && 'bg-good',
            tone === 'warning' && 'bg-warning',
            tone === 'critical' && 'bg-critical',
          )}
          style={{ width: `${Math.round(value * 100)}%` }}
        />
      </div>
      <span className="num text-xs text-ink-2">{label}</span>
    </div>
  )
}

/** A term/description pair for use inside a two-column <dl> grid. */
export function DescItem({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-ink-3">{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  )
}

/** Dropdown is a menu button; it closes on outside click, Escape or item selection. */
export function Dropdown({
  label,
  trigger,
  triggerClassName,
  align = 'start',
  side,
  contentClassName,
  children,
}: {
  label: string
  trigger: ReactNode
  triggerClassName?: string
  align?: 'start' | 'end'
  side?: 'top' | 'bottom'
  contentClassName?: string
  children: (close: () => void) => ReactNode
}) {
  const [open, setOpen] = useState(false)
  useOnNavigate(() => setOpen(false))
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        aria-label={label}
        className={clsx(
          'flex min-w-0 items-center gap-1.5 rounded-md text-sm focus-visible:outline-2 focus-visible:outline-accent',
          triggerClassName,
        )}
      >
        {trigger}
      </DropdownMenuTrigger>
      <DropdownMenuContent align={align} side={side} className={cn('w-64', contentClassName)}>
        {children(() => setOpen(false))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function MenuItem({
  icon,
  selected,
  onClick,
  tone,
  children,
}: {
  icon?: ReactNode
  selected?: boolean
  onClick: () => void
  tone?: 'danger'
  children: ReactNode
}) {
  return (
    <DropdownMenuItem onSelect={onClick} selected={selected} tone={tone} aria-current={selected || undefined}>
      {icon}
      <span className="min-w-0 flex-1 truncate">{children}</span>
    </DropdownMenuItem>
  )
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DropdownMenuLabel>{children}</DropdownMenuLabel>
}

export function MenuSeparator() {
  return <DropdownMenuSeparator />
}
