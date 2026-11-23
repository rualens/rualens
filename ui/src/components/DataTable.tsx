import { useTable, type ColumnDef, type Row, type RowData, type SortingState } from '@tanstack/react-table'
import clsx from 'clsx'
import { ArrowDown, ArrowDownUp, ArrowUp, Search, SlidersHorizontal } from 'lucide-react'
import { Fragment, useState, type MouseEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

import { tableFeaturesSet, type TableFeatures } from '../lib/table'
import { Button, Dropdown, Input, MenuItem } from './ui'
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader } from './ui/sheet'

// Clicks on these elements inside a row do their own thing instead of opening the row.
const interactive = 'a, button, input, select, textarea, label, [role="menuitem"], [data-no-row-click]'

/**
 * DataTable renders a list: sortable headers, numbers right-aligned, clickable rows and a header that
 * sticks below the top bar. Below the sm breakpoint every row becomes a card with labelled fields.
 * Sorting runs on the loaded rows, so server-paginated lists pass `sortable={false}`.
 */
export function DataTable<T extends RowData>({
  columns,
  data,
  rowHref,
  rowKey,
  rowClassName,
  sortable = true,
  initialSort,
  sorting: sortingProp,
  onSortingChange,
  manualSorting,
  label,
  onRowClick,
  renderDetail,
}: {
  columns: ColumnDef<TableFeatures, T, any>[]
  data: T[]
  /** Makes the whole row (and card) open this link. Keep a real link in the primary cell for keyboard users. */
  rowHref?: (row: T) => string
  rowKey?: (row: T) => string
  rowClassName?: (row: T) => string | undefined
  sortable?: boolean
  initialSort?: SortingState
  /** Controlled sorting, for a sort picker outside the table (the phone list bar). */
  sorting?: SortingState
  onSortingChange?: (s: SortingState) => void
  /** The data comes sorted, such as by the server: the headers set the sorting without reordering rows. */
  manualSorting?: boolean
  label: string
  /** Handles a click anywhere on the row, such as expanding it, when it has no link. */
  onRowClick?: (row: T) => void
  /** Content shown in a full-width row below the row, such as its expanded details. */
  renderDetail?: (row: T) => ReactNode
}) {
  const navigate = useNavigate()
  const [ownSorting, setOwnSorting] = useState<SortingState>(initialSort ?? [])
  const sorting = sortingProp ?? ownSorting
  const setSorting = (u: SortingState | ((old: SortingState) => SortingState)) => {
    const next = typeof u === 'function' ? u(sorting) : u
    if (onSortingChange) onSortingChange(next)
    else setOwnSorting(next)
  }
  const table = useTable({
    features: tableFeaturesSet,
    columns,
    data,
    getRowId: rowKey ? (r: T) => rowKey(r) : undefined,
    enableSorting: sortable,
    enableSortingRemoval: false,
    manualSorting,
    state: { sorting },
    onSortingChange: setSorting,
  })

  const open = (row: Row<TableFeatures, T>, e: MouseEvent) => {
    if ((e.target as HTMLElement).closest(interactive)) return
    if (window.getSelection()?.toString()) return
    if (onRowClick) return onRowClick(row.original)
    if (!rowHref) return
    const href = rowHref(row.original)
    if (e.metaKey || e.ctrlKey) window.open(href, '_blank')
    else void navigate(href)
  }

  return (
    <div className="data-table">
      <table className="w-full border-separate border-spacing-0 text-left text-[13.5px]" aria-label={label}>
        <thead>
          {table.getHeaderGroups().map((group) => (
            <tr key={group.id}>
              {group.headers.map((header) => {
                const meta = header.column.columnDef.meta
                const sorted = header.column.getIsSorted()
                const canSort = header.column.getCanSort()
                return (
                  <th
                    key={header.id}
                    scope="col"
                    aria-sort={sorted ? (sorted === 'asc' ? 'ascending' : 'descending') : undefined}
                    className={clsx(meta?.align === 'end' && 'text-right', meta?.secondary && 'secondary', meta?.className)}
                  >
                    {header.isPlaceholder ? null : canSort ? (
                      <button
                        type="button"
                        onClick={header.column.getToggleSortingHandler()}
                        className={clsx('inline-flex items-center gap-1 hover:text-ink', sorted && 'text-ink')}
                      >
                        <table.FlexRender header={header} />
                        {sorted === 'asc' ? (
                          <ArrowUp className="size-3" aria-hidden />
                        ) : sorted === 'desc' ? (
                          <ArrowDown className="size-3" aria-hidden />
                        ) : null}
                      </button>
                    ) : (
                      <table.FlexRender header={header} />
                    )}
                  </th>
                )
              })}
            </tr>
          ))}
        </thead>
        <tbody>
          {table.getRowModel().rows.map((row) => {
            const detail = renderDetail?.(row.original)
            const clickable = !!(rowHref || onRowClick)
            return (
              <Fragment key={row.id}>
                <tr
                  onClick={clickable ? (e) => open(row, e) : undefined}
                  className={clsx(clickable && 'clickable', detail != null && 'expanded', rowClassName?.(row.original))}
                >
                  {row.getAllCells().map((cell) => {
                    const meta = cell.column.columnDef.meta
                    const header = cell.column.columnDef.header
                    return (
                      <td
                        key={cell.id}
                        data-label={meta?.label ?? (typeof header === 'string' ? header : undefined)}
                        className={clsx(
                          meta?.align === 'end' && 'num text-right',
                          meta?.secondary && 'secondary',
                          meta?.primary && 'primary',
                          meta?.hideOnPhone && 'phone-hidden',
                          meta?.className,
                        )}
                      >
                        <table.FlexRender cell={cell} />
                      </td>
                    )
                  })}
                </tr>
                {detail != null && (
                  <tr className="detail">
                    <td colSpan={row.getAllCells().length}>{detail}</td>
                  </tr>
                )}
              </Fragment>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

/** Truncate cuts a long value with an ellipsis; a tap shows it in full, since touch screens have no title tooltip. */
export function Truncate({ children, className }: { children: string; className?: string }) {
  const [full, setFull] = useState(false)
  return (
    <span
      title={children}
      data-no-row-click={full || undefined}
      onClick={(e) => {
        const el = e.currentTarget
        if (full || el.scrollWidth > el.clientWidth) {
          e.stopPropagation()
          setFull(!full)
        }
      }}
      className={clsx('block', full ? 'break-all whitespace-normal' : 'truncate', className)}
    >
      {children}
    </span>
  )
}

/** A sort the phone list bar offers, since the table header is hidden there. */
export interface SortOption {
  label: string
  sorting: SortingState
}

/**
 * ListToolbar sits above a list: search on the left, filters and then the segments on the right,
 * wrapping but staying right-aligned. Below the sm breakpoint it becomes a sticky bar with a sort
 * picker and a Filters button that opens the same controls in a bottom sheet; the segments stay
 * on the page above it.
 */
export function ListToolbar({
  search,
  children,
  segments,
  active = 0,
  onReset,
  sort,
}: {
  search?: ReactNode
  children?: ReactNode
  /** Segments that split the list, such as open and resolved alerts. */
  segments?: ReactNode
  /** How many filters differ from their default, shown on the Filters button. */
  active?: number
  onReset?: () => void
  sort?: { options: SortOption[]; value: SortingState; onChange: (s: SortingState) => void }
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const same = (a: SortingState, b: SortingState) => a.length === b.length && a.every((x, i) => x.id === b[i].id && x.desc === b[i].desc)
  const current = sort?.options.find((o) => same(o.sorting, sort.value)) ?? sort?.options[0]
  return (
    <>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-x-3 gap-y-2 max-sm:hidden">
        {search && <div className="w-72">{search}</div>}
        {(children || segments) && (
          <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
            {children}
            {segments}
          </div>
        )}
      </div>
      {segments && <div className="mb-2 sm:hidden">{segments}</div>}
      {(search || children) && (
        <div className="sticky top-(--topbar-h) z-10 -mx-1 mb-2 flex gap-2 bg-bg px-1 pt-1 pb-2 sm:hidden">
          {sort && current && (
            <Dropdown
              label={t('table.sort')}
              triggerClassName="h-11 flex-1 justify-center rounded-full border border-line-strong bg-surface px-3 font-medium"
              trigger={
                <>
                  <ArrowDownUp className="size-4 shrink-0" aria-hidden />
                  <span className="truncate">{t('table.sortBy', { label: current.label })}</span>
                </>
              }
            >
              {() =>
                sort.options.map((o) => (
                  <MenuItem key={o.label} selected={o === current} onClick={() => sort.onChange(o.sorting)}>
                    {o.label}
                  </MenuItem>
                ))
              }
            </Dropdown>
          )}
          <Button onClick={() => setOpen(true)} className="h-11 flex-1 rounded-full">
            <SlidersHorizontal aria-hidden />
            {t('table.filters')}
            {active > 0 && (
              <span className="num grid h-4.5 min-w-4.5 place-items-center rounded-full bg-ink px-1 text-[11px] text-accent-ink">
                {active}
              </span>
            )}
          </Button>
        </div>
      )}
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="bottom">
          <div className="mx-auto mt-2 h-1 w-9 shrink-0 rounded-full bg-line-strong" aria-hidden />
          <SheetHeader title={t('table.filters')} />
          <SheetBody className="flex flex-col gap-3 [&_button[data-filter]]:w-full [&_select]:w-full [&_select]:max-w-none">
            {search}
            {children}
          </SheetBody>
          <SheetFooter className="flex-nowrap pb-[max(12px,env(safe-area-inset-bottom))]">
            {onReset && (
              <Button variant="ghost" onClick={onReset}>
                {t('table.reset')}
              </Button>
            )}
            <Button variant="primary" className="flex-1" onClick={() => setOpen(false)}>
              {t('table.showResults')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
    </>
  )
}

/** SearchInput is the search field of a list toolbar. */
export function SearchInput({
  value,
  onChange,
  onCommit,
  placeholder,
  label,
}: {
  value: string
  onChange: (v: string) => void
  /** Called on Enter and on blur, for searches that run on the server. */
  onCommit?: (v: string) => void
  placeholder: string
  label: string
}) {
  return (
    <form
      role="search"
      onSubmit={(e) => {
        e.preventDefault()
        onCommit?.(value.trim())
      }}
      className="relative"
    >
      <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-ink-3" aria-hidden />
      <Input
        type="search"
        aria-label={label}
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onBlur={() => onCommit?.(value.trim())}
        className="peer pr-9 pl-9"
      />
      {/* "/" focuses the search (CommandPalette); the hint goes away while typing. */}
      <kbd
        className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 rounded border border-line-strong bg-surface px-1.5 font-mono text-[11px] text-ink-3 peer-focus:hidden peer-[:not(:placeholder-shown)]:hidden pointer-coarse:hidden"
        aria-hidden
      >
        /
      </kbd>
    </form>
  )
}
