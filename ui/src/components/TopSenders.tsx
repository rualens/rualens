import { useCallback, useMemo } from 'react'
import { Link, useLocation } from 'react-router'

import { fmtNumber, fmtPercent, ratio } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { senderConcerning, senderKindLabel } from '../lib/senders'
import { columnHelper } from '../lib/table'
import type { Sender } from '../lib/types'
import { DataTable } from './DataTable'
import { TextLink } from './RatesPanel'
import { SenderAvatar, SenderStatus } from './SenderStatus'
import { Card, CardHeader, RateBar, Spinner } from './ui'

const col = columnHelper<Sender>()

/** senderHref opens a sender's details on the Senders page, with the current filters. */
function senderHref(orgId: string, search: string, s: Sender) {
  const p = new URLSearchParams(search)
  p.set('sender', s.key)
  return `/o/${orgId}/senders?${p}`
}

/**
 * TopSenders lists the busiest senders, each linking to its details on the Senders page. search is the query the
 * links keep, the current one by default.
 */
export function TopSenders({
  senders,
  search: searchProp,
  description = 'Services sending as your domains, grouped by provider or network.',
  max = 6,
}: {
  senders?: Sender[]
  search?: string
  description?: string
  max?: number
}) {
  const { orgId } = useOrg()
  const location = useLocation()
  const search = searchProp ?? location.search
  const href = useCallback((s: Sender) => senderHref(orgId, search, s), [orgId, search])
  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: 'Sender',
          meta: { primary: true },
          cell: ({ row: { original: s } }) => (
            <Link to={href(s)} className="flex max-w-full items-center gap-2.5">
              <SenderAvatar s={s} />
              <span className="min-w-0">
                <span className="block max-w-64 truncate font-medium" title={s.name}>
                  {s.name}
                </span>
                <span className="block text-xs text-ink-3">
                  {senderKindLabel[s.kind]}
                  {s.kind !== 'ip' && ` · ${fmtNumber(s.ip_count)} ${s.ip_count === 1 ? 'IP' : 'IPs'}`}
                </span>
              </span>
            </Link>
          ),
        }),
        col.display({ id: 'status', header: 'Status', cell: ({ row: { original: s } }) => <SenderStatus s={s} /> }),
        col.accessor('messages', { header: 'Messages', meta: { align: 'end' }, cell: (c) => fmtNumber(c.getValue()) }),
        col.display({
          id: 'pass',
          header: 'DMARC pass',
          cell: ({ row: { original: s } }) => <RateBar value={ratio(s.compliant, s.messages)} label={fmtPercent(s.compliant, s.messages)} />,
        }),
        col.display({
          id: 'dkim',
          header: 'DKIM',
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.dkim_aligned, s.messages, 0)}</span>,
        }),
        col.display({
          id: 'spf',
          header: 'SPF',
          meta: { align: 'end', secondary: true },
          cell: ({ row: { original: s } }) => <span className="num text-ink-2">{fmtPercent(s.spf_aligned, s.messages, 0)}</span>,
        }),
      ]),
    [href],
  )
  const list = senders ?? []
  return (
    <Card>
      <CardHeader
        title="Top senders"
        description={description}
        actions={
          list.length > 0 && (
            <TextLink to={`/o/${orgId}/senders${search}`}>
              All {fmtNumber(list.length)} {list.length === 1 ? 'sender' : 'senders'}
            </TextLink>
          )
        }
      />
      {!senders ? (
        <Spinner />
      ) : (
        <DataTable
          label="Top senders"
          columns={columns}
          data={list.slice(0, max)}
          rowKey={(s) => s.key}
          rowHref={href}
          sortable={false}
          rowClassName={(s) => (!s.is_approved && senderConcerning(s) > 0 ? 'failing' : undefined)}
        />
      )}
    </Card>
  )
}

