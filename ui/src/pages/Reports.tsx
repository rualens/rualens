import { useQuery } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'

import { ExportCSV } from '../components/ExportCSV'
import { Filters } from '../components/Filters'
import { Badge, Card, EmptyState, ErrorBox, Input, PageHeader, Pagination, RateBar, Spinner, Table, Td, Th } from '../components/ui'
import { api, qs } from '../lib/api'
import { fmtDate, fmtNumber, fmtPercent, policyTone, ratio } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import type { Page, ReportSummary } from '../lib/types'

const pageSize = 50

export default function ReportsPage() {
  const { orgId, base } = useOrg()
  const f = useFilters()
  const [params, setParams] = useSearchParams()
  const offset = Number(params.get('offset') ?? 0)
  const [reporter, setReporter] = useState(params.get('reporter') ?? '')
  const q = qs({ ...f.query, reporter: params.get('reporter'), limit: pageSize, offset })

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

  return (
    <>
      <PageHeader
        title="Aggregate reports"
        description="Daily summaries sent by receivers (rua)."
        actions={
          <>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                setParam('reporter', reporter.trim())
              }}
            >
              <label className="sr-only" htmlFor="reporter">
                Reporter
              </label>
              <Input
                id="reporter"
                placeholder="Filter by reporter…"
                value={reporter}
                onChange={(e) => setReporter(e.target.value)}
                onBlur={() => setParam('reporter', reporter.trim())}
                className="w-48"
              />
            </form>
            <Filters />
            <ExportCSV
              path={`${base}/reports`}
              query={qs({ ...f.query, reporter: params.get('reporter') })}
              name="records"
            />
          </>
        }
      />
      {reports.error && <ErrorBox error={reports.error} />}
      <Card>
        {reports.isPending ? (
          <Spinner />
        ) : reports.data?.items.length === 0 ? (
          <EmptyState icon={<ScrollText className="size-8" />} title="No reports in this period" />
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th>Period</Th>
                  <Th>Domain</Th>
                  <Th>Reporter</Th>
                  <Th>Policy</Th>
                  <Th className="text-right">Messages</Th>
                  <Th>DMARC pass</Th>
                </tr>
              </thead>
              <tbody>
                {reports.data?.items.map((r) => (
                  <tr key={r.id} className="hover:bg-surface-2">
                    <Td className="whitespace-nowrap">
                      <Link to={`/o/${orgId}/reports/${r.id}`} className="font-medium hover:underline">
                        {fmtDate(r.date_begin)}
                      </Link>
                    </Td>
                    <Td>{r.domain}</Td>
                    <Td className="max-w-56 truncate text-ink-2" title={r.reporter_org}>
                      {r.reporter_org}
                    </Td>
                    <Td>
                      <Badge tone={policyTone(r.policy_p)} icon={false}>
                        {r.policy_p || 'none'}
                      </Badge>
                    </Td>
                    <Td className="tabular text-right">{fmtNumber(r.message_count)}</Td>
                    <Td>
                      <RateBar
                        value={ratio(r.compliant_count, r.message_count)}
                        label={fmtPercent(r.compliant_count, r.message_count)}
                      />
                    </Td>
                  </tr>
                ))}
              </tbody>
            </Table>
            <Pagination
              offset={offset}
              limit={pageSize}
              total={reports.data?.total ?? 0}
              onChange={(o) => setParam('offset', o ? String(o) : '')}
            />
          </>
        )}
      </Card>
    </>
  )
}
