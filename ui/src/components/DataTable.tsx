import { useTable, type ColumnDef, type Row, type RowData, type SortingState } from '@tanstack/react-table'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, Search } from 'lucide-react'
import { Fragment, useState, type MouseEvent, type ReactNode } from 'react'
import { useNavigate } from 'react-router'

import { tableFeaturesSet, type TableFeatures } from '../lib/table'
import { Input } from './ui'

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
  label: string
  /** Handles a click anywhere on the row, such as expanding it, when it has no link. */
  onRowClick?: (row: T) => void
  /** Content shown in a full-width row below the row, such as its expanded details. */
  renderDetail?: (row: T) => ReactNode
}) {
  const navigate = useNavigate()
  const [sorting, setSorting] = useState<SortingState>(initialSort ?? [])
  const table = useTable({
    features: tableFeaturesSet,
    columns,
    data,
    getRowId: rowKey ? (r: T) => rowKey(r) : undefined,
    enableSorting: sortable,
    enableSortingRemoval: false,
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

/** ListToolbar sits above a list: search on the left, filters on the right, wrapping but staying right-aligned. */
export function ListToolbar({ search, children }: { search?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-3 flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
      {search && <div className="w-full sm:w-72">{search}</div>}
      {children && <div className="ml-auto flex flex-wrap items-center justify-end gap-2">{children}</div>}
    </div>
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
        className="pl-9"
      />
    </form>
  )
}
