import { useQuery } from '@tanstack/react-query'
import { EyeOff, FileWarning } from 'lucide-react'
import { Link, useSearchParams } from 'react-router'

import { ExportCSV } from '../components/ExportCSV'
import { Filters } from '../components/Filters'
import { Badge, Card, EmptyState, ErrorBox, PageHeader, Pagination, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtDateTime } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import type { ForensicSummary, Page } from '../lib/types'

const pageSize = 50

export default function ForensicPage() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const q = qs({ ...f.query, limit: pageSize, offset })
  const reports = useQuery({
    queryKey: ['forensic', orgId, q],
    queryFn: () => api.get<Page<ForensicSummary>>(`${base}/forensic${q}`),
    placeholderData: (prev) => prev,
  })

  return (
    <>
      <PageHeader
        title="Failure reports"
        description="Per-message reports of DMARC failures (ruf). Few receivers send them."
        actions={
          <>
            <Filters />
            <ExportCSV path={`${base}/forensic`} query={qs(f.query)} name="failure-reports" />
          </>
        }
      />
      {reports.error && <ErrorBox error={reports.error} />}
      <Card>
        {reports.isPending ? (
          <Spinner />
        ) : reports.data?.items.length === 0 ? (
          <EmptyState icon={<FileWarning className="size-8" />} title="No failure reports in this period">
            Failure reports are only sent when your DMARC record has a ruf= address, and many receivers do not send them
            at all.
          </EmptyState>
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th>Arrival</Th>
                  <Th>Domain</Th>
                  <Th>Source IP</Th>
                  <Th>From / Subject</Th>
                  <Th>Failure</Th>
                  <Th>Delivery</Th>
                </tr>
              </thead>
              <tbody>
                {reports.data?.items.map((r) => (
                  <tr key={r.id} className="hover:bg-surface-2">
                    <Td className="whitespace-nowrap">
                      <Link to={`/o/${orgId}/forensic/${r.id}`} className="font-medium hover:underline">
                        {fmtDateTime(r.arrival_date ?? r.created_at)}
                      </Link>
                    </Td>
                    <Td>{r.domain || '–'}</Td>
                    <Td className="font-mono text-xs">{r.source_ip ?? '–'}</Td>
                    <Td className="max-w-72">
                      <div className="truncate text-xs" title={r.original_from}>
                        {r.original_from || r.original_mail_from || '–'}
                      </div>
                      {r.redacted ? (
                        <div className="flex items-center gap-1 text-xs text-ink-3">
                          <EyeOff className="size-3.5" aria-hidden /> Redacted
                        </div>
                      ) : (
                        <div className="truncate text-xs text-ink-3" title={r.original_subject}>
                          {r.original_subject}
                        </div>
                      )}
                    </Td>
                    <Td>{r.auth_failure ? <Badge tone="critical">{r.auth_failure}</Badge> : '–'}</Td>
                    <Td className="text-ink-2">{r.delivery_result || '–'}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
            <Pagination
              offset={offset}
              limit={pageSize}
              total={reports.data?.total ?? 0}
              onChange={(o) => {
                const p = new URLSearchParams(params)
                if (o) p.set('offset', String(o))
                else p.delete('offset')
                setParams(p, { replace: true })
              }}
            />
          </>
        )}
      </Card>
    </>
  )
}
