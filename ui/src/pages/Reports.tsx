import { useQuery } from '@tanstack/react-query'
import type { SortingState } from '@tanstack/react-table'
import { ScrollText, Upload } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar, SearchInput, Truncate } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { Button, Card, EmptyState, ErrorBox, PageHeader, Pagination, RateBar, Spinner } from '../components/ui'
import { Switch } from '../components/ui/switch'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { fmtDate, fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import type { Page, ReportSummary } from '../lib/types'

const col = columnHelper<ReportSummary>()
const noReports: ReportSummary[] = []
const sortOptions = [
  { label: 'Newest', sorting: [{ id: 'date', desc: true }] },
  { label: 'Most messages', sorting: [{ id: 'messages', desc: true }] },
  { label: 'Most failed', sorting: [{ id: 'failed', desc: true }] },
  { label: 'Lowest DMARC pass', sorting: [{ id: 'pass', desc: false }] },
]

/** The sort parameter of the API from the table sorting, and back. */
const sortParam = (s: SortingState) => (s[0] ? `${s[0].desc ? '-' : ''}${s[0].id}` : '')
const sortingOf = (v: string | null): SortingState =>
  v ? [{ id: v.replace(/^-/, ''), desc: v.startsWith('-') }] : sortOptions[0].sorting

export default function ReportsPage() {
  const { orgId, base, canAdmin } = useOrg()
  const importDialog = useDialogParam('import')
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const [reporter, setReporter] = useState(params.get('reporter') ?? '')
  const sorting = sortingOf(params.get('sort'))
  const failing = params.get('failing') === 'true'
  const q = qs({ ...f.query, reporter: params.get('reporter'), failing: failing ? 'true' : '', sort: params.get('sort'), limit, offset })

  const reports = useQuery({
    queryKey: ['reports', orgId, q],
    queryFn: () => api.get<Page<ReportSummary>>(`${base}/reports${q}`),
    placeholderData: (prev) => prev,
  })

  const setParam = (k: string, v: string) => {
    const p = new URLSearchParams(params)
    if (v) p.set(k, v)
    else p.delete(k)
    if (k !== 'offset') p.delete('offset')
    setParams(p, { replace: true })
  }

  const exportCSV = useExportCSV(
    `${base}/reports`,
    qs({ ...f.query, reporter: params.get('reporter'), failing: failing ? 'true' : '' }),
    'records',
  )
  const setSorting = (s: SortingState) => setParam('sort', sortParam(s) === '-date' ? '' : sortParam(s))

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('date_begin', {
          id: 'date',
          header: 'Period',
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/reports/${c.row.original.id}`} className="font-medium whitespace-nowrap">
              {fmtDate(c.getValue())}
            </Link>
          ),
        }),
        col.accessor('domain', { header: 'Domain', cell: (c) => <Truncate className="max-w-56">{c.getValue()}</Truncate> }),
        col.accessor('reporter_org', {
          id: 'reporter',
          header: 'Reporter',
          cell: (c) => <Truncate className="max-w-56 text-ink-2">{c.getValue()}</Truncate>,
        }),
        col.accessor('message_count', { id: 'messages', header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.accessor((r) => r.message_count - r.compliant_count, {
          id: 'failed',
          header: 'Failed',
          meta: { align: 'end' },
          cell: (c) => <span className={c.getValue() ? 'text-critical-ink' : 'text-ink-3'}>{fmtNumber(c.getValue())}</span>,
        }),
        col.accessor((r) => (r.message_count ? ratio(r.compliant_count, r.message_count) : undefined), {
          id: 'pass',
          header: 'DMARC pass',
          sortUndefined: 'first',
          cell: ({ row: { original: r } }) =>
            r.message_count ? (
              <RateBar value={ratio(r.compliant_count, r.message_count)} label={fmtPercent(r.compliant_count, r.message_count)} />
            ) : (
              <span className="text-ink-3">–</span>
            ),
        }),
      ]),
    [orgId],
  )

  return (
    <>
      <PageHeader
        title="Aggregate reports"
        description="Daily summaries sent by receivers (rua)."
        secondary={[exportCSV]}
        actions={
          canAdmin && (
            <Button onClick={() => importDialog.open()}>
              <Upload aria-hidden /> Import
            </Button>
          )
        }
      />
      <ListToolbar
        active={f.active + (params.get('reporter') ? 1 : 0) + (failing ? 1 : 0)}
        sort={{ options: sortOptions, value: sorting, onChange: setSorting }}
        onReset={() => {
          setReporter('')
          setParams({}, { replace: true })
        }}
        search={
          <SearchInput
            label="Reporter"
            placeholder="Filter by reporter…"
            value={reporter}
            onChange={setReporter}
            onCommit={(v) => setParam('reporter', v)}
          />
        }
      >
        <label className="inline-flex h-9 items-center gap-2 text-sm whitespace-nowrap text-ink-2 pointer-coarse:h-11">
          <Switch checked={failing} onCheckedChange={(v) => setParam('failing', v ? 'true' : '')} />
          With failures
        </label>
        <Filters />
      </ListToolbar>
      {reports.error && <ErrorBox error={reports.error} />}
      <Card>
        {reports.isPending ? (
          <Spinner />
        ) : reports.data?.items.length === 0 ? (
          <EmptyState icon={<ScrollText />} title={failing ? 'No reports with failures in this period' : 'No reports in this period'} />
        ) : (
          <>
            <DataTable
              label="Aggregate reports"
              columns={columns}
              data={reports.data?.items ?? noReports}
              rowKey={(r) => String(r.id)}
              rowHref={(r) => `/o/${orgId}/reports/${r.id}`}
              sorting={sorting}
              onSortingChange={setSorting}
              manualSorting
            />
            <Pagination
              offset={offset}
              limit={limit}
              total={reports.data?.total ?? 0}
              onChange={(o) => setParam('offset', o ? String(o) : '')}
              onLimitChange={(n) => setParam('limit', n === 50 ? '' : String(n))}
            />
          </>
        )}
      </Card>
    </>
  )
}
