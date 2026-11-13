import { useQuery } from '@tanstack/react-query'
import { BellOff } from 'lucide-react'
import { Link, useSearchParams } from 'react-router'

import { Badge, Card, EmptyState, ErrorBox, PageHeader, Pagination, Select, Spinner, Table, Td, Th } from '../components/ui'
import { alertLink, alertTypeLabel, alertTypes } from '../lib/alerts'
import { api, qs } from '../lib/api'
import { fmtDateTime, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { Alert, Page } from '../lib/types'

const pageSize = 50

export default function AlertsPage() {
  const { orgId, base } = useOrg()
  const [params, setParams] = useSearchParams()
  const state = params.get('state') ?? ''
  const type = params.get('type') ?? ''
  const offset = Number(params.get('offset') ?? 0)
  const q = qs({ state, type, limit: pageSize, offset })
  const alerts = useQuery({
    queryKey: ['alerts', orgId, q],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts${q}`),
    placeholderData: (prev) => prev,
  })

  const update = (key: string, value: string) => {
    const p = new URLSearchParams(params)
    if (value) p.set(key, value)
    else p.delete(key)
    if (key !== 'offset') p.delete('offset')
    setParams(p, { replace: true })
  }

  return (
    <>
      <PageHeader
        title="Alerts"
        description="Raised by the alert rules of this organization. Open alerts are listed first."
        actions={
          <div className="flex flex-wrap gap-2">
            <Select aria-label="State" value={state} onChange={(e) => update('state', e.target.value)}>
              <option value="">All states</option>
              <option value="open">Open</option>
              <option value="resolved">Resolved</option>
            </Select>
            <Select aria-label="Type" value={type} onChange={(e) => update('type', e.target.value)}>
              <option value="">All types</option>
              {Object.entries(alertTypes).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </Select>
          </div>
        }
      />
      {alerts.error && <ErrorBox error={alerts.error} />}
      <Card>
        {alerts.isPending ? (
          <Spinner />
        ) : alerts.data?.items.length === 0 ? (
          <EmptyState icon={<BellOff className="size-8" />} title={state === 'open' ? 'No open alerts' : 'No alerts'}>
            Alerts open when a rule fires, for example when a new sender fails DMARC or a domain stops receiving reports,
            and resolve on their own when the condition clears.
          </EmptyState>
        ) : (
          <>
            <Table>
              <thead>
                <tr>
                  <Th>State</Th>
                  <Th>Alert</Th>
                  <Th>Type</Th>
                  <Th>Opened</Th>
                  <Th>Resolved</Th>
                </tr>
              </thead>
              <tbody>
                {alerts.data?.items.map((a) => (
                  <tr key={a.id} className="hover:bg-surface-2">
                    <Td>
                      <Badge tone={a.state === 'open' ? 'critical' : 'good'}>{a.state === 'open' ? 'Open' : 'Resolved'}</Badge>
                    </Td>
                    <Td className="max-w-xl">
                      <Link to={alertLink(orgId, a)} className="font-medium hover:underline">
                        {a.summary}
                      </Link>
                    </Td>
                    <Td className="whitespace-nowrap text-ink-2">{alertTypeLabel(a.type)}</Td>
                    <Td className="whitespace-nowrap" title={fmtDateTime(a.opened_at)}>
                      {fmtRelative(a.opened_at)}
                    </Td>
                    <Td className="whitespace-nowrap text-ink-2" title={fmtDateTime(a.resolved_at)}>
                      {a.resolved_at ? fmtRelative(a.resolved_at) : '–'}
                    </Td>
                  </tr>
                ))}
              </tbody>
            </Table>
            <Pagination offset={offset} limit={pageSize} total={alerts.data?.total ?? 0} onChange={(o) => update('offset', o ? String(o) : '')} />
          </>
        )}
      </Card>
    </>
  )
}
