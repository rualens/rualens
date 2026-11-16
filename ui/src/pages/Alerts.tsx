import { useQuery } from '@tanstack/react-query'
import { BellOff } from 'lucide-react'
import { useMemo } from 'react'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar } from '../components/DataTable'
import { Badge, Card, EmptyState, ErrorBox, PageHeader, Pagination, Select, Spinner } from '../components/ui'
import { alertLink, alertTypeLabel, alertTypes } from '../lib/alerts'
import { api, qs } from '../lib/api'
import { fmtDateTime, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { columnHelper } from '../lib/table'
import type { Alert, Page } from '../lib/types'

const col = columnHelper<Alert>()
const noAlerts: Alert[] = []

export default function AlertsPage() {
  const { orgId, base } = useOrg()
  const [params, setParams] = useSearchParams()
  const state = params.get('state') ?? ''
  const type = params.get('type') ?? ''
  const offset = Number(params.get('offset') ?? 0)
  const limit = Number(params.get('limit') ?? 50)
  const q = qs({ state, type, limit, offset })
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

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('summary', {
          header: 'Alert',
          meta: { primary: true },
          cell: (c) => (
            <Link to={alertLink(orgId, c.row.original)} className="font-medium">
              {c.getValue()}
            </Link>
          ),
        }),
        col.accessor('state', {
          header: 'State',
          cell: (c) => (
            <Badge tone={c.getValue() === 'open' ? 'critical' : 'good'}>{c.getValue() === 'open' ? 'Open' : 'Resolved'}</Badge>
          ),
        }),
        col.accessor('type', { header: 'Type', cell: (c) => <span className="whitespace-nowrap text-ink-2">{alertTypeLabel(c.getValue())}</span> }),
        col.accessor('opened_at', {
          header: 'Opened',
          cell: (c) => (
            <span className="whitespace-nowrap" title={fmtDateTime(c.getValue())}>
              {fmtRelative(c.getValue())}
            </span>
          ),
        }),
        col.accessor('resolved_at', {
          header: 'Resolved',
          cell: (c) => (
            <span className="whitespace-nowrap text-ink-2" title={fmtDateTime(c.getValue())}>
              {c.getValue() ? fmtRelative(c.getValue()) : '–'}
            </span>
          ),
        }),
      ]),
    [orgId],
  )

  return (
    <>
      <PageHeader title="Alerts" description="Raised by the alert rules of this organization. Open alerts are listed first." />
      <ListToolbar active={(state ? 1 : 0) + (type ? 1 : 0)} onReset={() => setParams({}, { replace: true })}>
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
      </ListToolbar>
      {alerts.error && <ErrorBox error={alerts.error} />}
      <Card>
        {alerts.isPending ? (
          <Spinner />
        ) : alerts.data?.items.length === 0 ? (
          <EmptyState icon={<BellOff />} title={state === 'open' ? 'No open alerts' : 'No alerts'}>
            Alerts open when a rule fires, for example when a new sender fails DMARC or a domain stops receiving reports,
            and resolve on their own when the condition clears.
          </EmptyState>
        ) : (
          <>
            <DataTable
              label="Alerts"
              columns={columns}
              data={alerts.data?.items ?? noAlerts}
              rowKey={(a) => String(a.id)}
              rowHref={(a) => alertLink(orgId, a)}
              sortable={false}
            />
            <Pagination
              offset={offset}
              limit={limit}
              total={alerts.data?.total ?? 0}
              onChange={(o) => update('offset', o ? String(o) : '')}
              onLimitChange={(n) => update('limit', n === 50 ? '' : String(n))}
            />
          </>
        )}
      </Card>
    </>
  )
}
