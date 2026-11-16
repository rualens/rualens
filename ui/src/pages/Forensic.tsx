import { useQuery } from '@tanstack/react-query'
import { EyeOff, FileWarning } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'

import { DataTable, ListToolbar, Truncate } from '../components/DataTable'
import { Filters } from '../components/Filters'
import { Badge, Card, EmptyState, ErrorBox, PageHeader, Pagination, Spinner } from '../components/ui'
import { api, qs } from '../lib/api'
import { useExportCSV } from '../lib/export'
import { authFailureLabel, delivery, verdict } from '../lib/forensic'
import { fmtDateTime } from '../lib/format'
import { useFilters, useOrg } from '../lib/hooks'
import { columnHelper } from '../lib/table'
import type { ForensicSummary, Page } from '../lib/types'

const col = columnHelper<ForensicSummary>()
const noReports: ForensicSummary[] = []

export default function ForensicPage() {
  const { t } = useTranslation()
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
          header: t('forensic.list.arrival'),
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/forensic/${c.row.original.id}`} className="num font-medium whitespace-nowrap">
              {fmtDateTime(c.getValue())}
            </Link>
          ),
        }),
        col.display({
          id: 'message',
          header: t('forensic.list.message'),
          cell: ({ row: { original: r } }) => (
            <div className="max-w-72 min-w-0 text-xs">
              <Truncate>{r.original_from || r.original_mail_from || '–'}</Truncate>
              {r.redacted ? (
                <span className="flex items-center justify-end gap-1 text-ink-3 sm:justify-start">
                  <EyeOff className="size-3.5" aria-hidden /> {t('forensic.list.subjectRedacted')}
                </span>
              ) : (
                r.original_subject && <Truncate className="text-ink-3">{r.original_subject}</Truncate>
              )}
            </div>
          ),
        }),
        col.accessor('source_ip', { header: t('forensic.list.sourceIp'), cell: (c) => <span className="font-mono text-xs">{c.getValue() ?? '–'}</span> }),
        col.accessor('domain', { header: t('forensic.list.domain'), cell: (c) => c.getValue() || '–' }),
        col.accessor('verdict', {
          header: t('forensic.list.verdict'),
          cell: (c) => {
            const v = verdict(c.getValue())
            return (
              <span title={v.help}>
                <Badge tone={v.tone}>{v.label}</Badge>
              </span>
            )
          },
        }),
        col.accessor('auth_failure', {
          header: t('forensic.list.failure'),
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
          header: t('forensic.list.delivery'),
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
    [orgId, t],
  )

  return (
    <>
      <PageHeader
        title={t('nav.failure')}
        description={t('forensic.list.description')}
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
          <EmptyState icon={<FileWarning />} title={t('forensic.list.empty')}>
            {t('forensic.list.emptyHelp')}
          </EmptyState>
        ) : (
          <>
            <DataTable
              label={t('nav.failure')}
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
