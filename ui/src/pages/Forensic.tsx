import { useQuery } from '@tanstack/react-query'
import { EyeOff, FileWarning } from 'lucide-react'
import { useMemo } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar, Truncate } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { Badge, Card, EmptyState, ErrorBox, PageHeader, Pagination, Spinner } from '../components/ui'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { authFailureLabel, delivery, verdicts } from '../lib/forensic'
import { fmtDateTime } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { columnHelper } from '../lib/table'
import type { ForensicSummary, Page } from '../lib/types'

const col = columnHelper<ForensicSummary>()
const noReports: ForensicSummary[] = []

export default function ForensicPage() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const q = qs({ ...f.query, limit, offset })
  const reports = useQuery({
    queryKey: ['forensic', orgId, q],
    queryFn: () => api.get<Page<ForensicSummary>>(`${base}/forensic${q}`),
    placeholderData: (prev) => prev,
  })

  const setParam = (k: string, v: string) => {
    const p = new URLSearchParams(params)
    if (v) p.set(k, v)
    else p.delete(k)
    if (k !== 'offset') p.delete('offset')
    setParams(p, { replace: true })
  }

  const exportCSV = useExportCSV(`${base}/forensic`, qs(f.query), 'failure-reports')

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor((r) => r.arrival_date ?? r.created_at, {
          id: 'arrival',
          header: 'Arrival',
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/forensic/${c.row.original.id}`} className="num font-medium whitespace-nowrap">
              {fmtDateTime(c.getValue())}
            </Link>
          ),
        }),
        col.display({
          id: 'message',
          header: 'From / Subject',
          cell: ({ row: { original: r } }) => (
            <div className="max-w-72 min-w-0 text-xs">
              <Truncate>{r.original_from || r.original_mail_from || '–'}</Truncate>
              {r.redacted ? (
                <span className="flex items-center justify-end gap-1 text-ink-3 sm:justify-start">
                  <EyeOff className="size-3.5" aria-hidden /> Subject redacted
                </span>
              ) : (
                r.original_subject && <Truncate className="text-ink-3">{r.original_subject}</Truncate>
              )}
            </div>
          ),
        }),
        col.accessor('source_ip', { header: 'Source IP', cell: (c) => <span className="font-mono text-xs">{c.getValue() ?? '–'}</span> }),
        col.accessor('domain', { header: 'Domain', cell: (c) => c.getValue() || '–' }),
        col.accessor('verdict', {
          header: 'Verdict',
          cell: (c) => {
            const v = verdicts[c.getValue()] ?? verdicts.unverified
            return (
              <span title={v.help}>
                <Badge tone={v.tone}>{v.label}</Badge>
              </span>
            )
          },
        }),
        col.accessor('auth_failure', {
          header: 'Failure',
          cell: (c) =>
            c.getValue() ? (
              <span className="flex flex-wrap gap-1">
                {c
                  .getValue()
                  .split(/[\s,]+/)
                  .filter(Boolean)
                  .map((x) => (
                    <span key={x} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs whitespace-nowrap text-ink-2">
                      {authFailureLabel(x)}
                    </span>
                  ))}
              </span>
            ) : (
              <span className="text-ink-3">–</span>
            ),
        }),
        col.accessor('delivery_result', {
          header: 'Delivery',
          cell: (c) => {
            const d = delivery(c.getValue())
            return (
              <span title={d.help}>
                <Badge tone={d.tone}>{d.label}</Badge>
              </span>
            )
          },
        }),
      ]),
    [orgId],
  )

  return (
    <>
      <PageHeader
        title="Failure reports"
        description="Per-message reports of DMARC failures (ruf). Few receivers send them."
        secondary={[exportCSV]}
      />
      <ListToolbar active={f.active} onReset={f.reset}>
        <Filters />
      </ListToolbar>
      {reports.error && <ErrorBox error={reports.error} />}
      <Card>
        {reports.isPending ? (
          <Spinner />
        ) : reports.data?.items.length === 0 ? (
          <EmptyState icon={<FileWarning />} title="No failure reports in this period">
            Failure reports are only sent when your DMARC record has a ruf= address, and many receivers do not send them
            at all.
          </EmptyState>
        ) : (
          <>
            <DataTable
              label="Failure reports"
              columns={columns}
              data={reports.data?.items ?? noReports}
              rowKey={(r) => String(r.id)}
              rowHref={(r) => `/o/${orgId}/forensic/${r.id}`}
              rowClassName={(r) => (r.verdict === 'spoofing' ? 'failing' : undefined)}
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
