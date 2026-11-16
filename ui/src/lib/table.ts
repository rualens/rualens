import {
  createColumnHelper,
  type RowData,
  createSortedRowModel,
  metaHelper,
  rowSortingFeature,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_datetime,
  sortFn_text,
  tableFeatures,
} from '@tanstack/react-table'

/** How a column shows in the shared data table. */
export interface ColumnMeta {
  /** Right-aligns the header and cells, for numbers. */
  align?: 'end'
  /** A secondary column (such as a sparkline) that hides below 1280px before the table would scroll. */
  secondary?: boolean
  /** The card title on phones: shown first, full width and without a label. */
  primary?: boolean
  /** Hidden in the phone card layout. */
  hideOnPhone?: boolean
  /** Label in the phone card layout, when the header is not plain text. */
  label?: string
  className?: string
}

export const tableFeaturesSet = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns: { alphanumeric: sortFn_alphanumeric, basic: sortFn_basic, datetime: sortFn_datetime, text: sortFn_text },
  columnMeta: metaHelper<ColumnMeta>(),
})

export type TableFeatures = typeof tableFeaturesSet

/** columnHelper builds typed column definitions for the shared data table. */
export const columnHelper = <T extends RowData>() => createColumnHelper<TableFeatures, T>()
