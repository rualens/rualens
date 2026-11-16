import { useQuery } from '@tanstack/react-query'
import { ScrollText, Upload } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar, SearchInput, Truncate } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { Badge, Button, Card, EmptyState, ErrorBox, PageHeader, Pagination, RateBar, Spinner } from '../components/ui'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { fmtDate, fmtNumber, fmtPercent, policyTone, ratio } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import type { Page, ReportSummary } from '../lib/types'

const col = columnHelper<ReportSummary>()
const noReports: ReportSummary[] = []

export default function ReportsPage() {
  const { orgId, base, canAdmin } = useOrg()
  const importDialog = useDialogParam('import')
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const [reporter, setReporter] = useState(params.get('reporter') ?? '')
  const q = qs({ ...f.query, reporter: params.get('reporter'), limit, offset })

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

  const exportCSV = useExportCSV(`${base}/reports`, qs({ ...f.query, reporter: params.get('reporter') }), 'records')

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('date_begin', {
          header: 'Period',
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/reports/${c.row.original.id}`} className="font-medium whitespace-nowrap">
              {fmtDate(c.getValue())}
            </Link>
          ),
        }),
        col.accessor('domain', { header: 'Domain' }),
        col.accessor('reporter_org', {
          header: 'Reporter',
          cell: (c) => <Truncate className="max-w-56 text-ink-2">{c.getValue()}</Truncate>,
        }),
        col.accessor('policy_p', {
          header: 'Policy',
          cell: (c) => (
            <Badge tone={policyTone(c.getValue())} icon={false}>
              {c.getValue() || 'none'}
            </Badge>
          ),
        }),
        col.accessor('message_count', { header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.display({
          id: 'pass',
          header: 'DMARC pass',
          cell: ({ row: { original: r } }) => (
            <RateBar value={ratio(r.compliant_count, r.message_count)} label={fmtPercent(r.compliant_count, r.message_count)} />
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
              <Upload aria-hidden /> Import reports
            </Button>
          )
        }
      />
      <ListToolbar
        active={f.active + (params.get('reporter') ? 1 : 0)}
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
        <Filters />
      </ListToolbar>
      {reports.error && <ErrorBox error={reports.error} />}
      <Card>
        {reports.isPending ? (
          <Spinner />
        ) : reports.data?.items.length === 0 ? (
          <EmptyState icon={<ScrollText />} title="No reports in this period" />
        ) : (
          <>
            <DataTable
              label="Aggregate reports"
              columns={columns}
              data={reports.data?.items ?? noReports}
              rowKey={(r) => String(r.id)}
              rowHref={(r) => `/o/${orgId}/reports/${r.id}`}
              sortable={false}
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
