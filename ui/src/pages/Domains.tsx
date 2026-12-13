import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Globe, ListPlus, MoreHorizontal, Plus, Send, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'

import { BulkDomainsModal } from '../components/BulkDomains'
import { DataTable, ListToolbar, SearchInput } from '../components/DataTable'
import { PolicyTag } from '../components/PolicyTag'
import { Sparkline } from '../components/Sparkline'
import { Badge, Button, Card, Dropdown, EmptyState, ErrorBox, Field, Input, MenuItem, Modal, PageHeader, RateBar, Spinner } from '../components/ui'
import { useConfirm } from '../lib/confirm'
import { api } from '../lib/api'
import { dailyPassRates, domainStatus, parentDomain } from '../lib/domains'
import { fmtNumber, fmtPercent, fmtRelative, meterTone, ratio } from '../lib/format'
import { useDomains, useOrg } from '../lib/hooks'
import { msg } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import type { Domain } from '../lib/types'

const col = columnHelper<Domain>()
const statusRank = (d: Domain) => ['critical', 'warning', 'info', 'neutral', 'good'].indexOf(domainStatus(d).tone)

const sortOptions = [
  { label: msg('reports.dmarcPass'), sorting: [{ id: 'pass', desc: true }] },
  { label: msg('topSenders.status'), sorting: [{ id: 'status', desc: false }] },
  { label: msg('reports.messages'), sorting: [{ id: 'messages_30d', desc: true }] },
  { label: msg('domains.lastReport'), sorting: [{ id: 'last_report', desc: true }] },
  { label: msg('domains.name'), sorting: [{ id: 'name', desc: false }] },
]

export default function DomainsPage() {
  const { t } = useTranslation()
  const { orgId, canAdmin } = useOrg()
  const domains = useDomains()
  const addDialog = useDialogParam('add')
  const bulkDialog = useDialogParam('bulk')
  const [search, setSearch] = useState('')
  const [sorting, setSorting] = useState(sortOptions[0].sorting)

  const rows = useMemo(() => {
    const q = search.trim().toLowerCase()
    return (domains.data ?? []).filter((d) => !q || d.name.toLowerCase().includes(q))
  }, [domains.data, search])

  const all = useMemo(() => domains.data ?? [], [domains.data])
  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: t('forensic.list.domain'),
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/domains/${c.row.original.id}`} className="block max-w-64 truncate font-medium" title={c.getValue()}>
              {c.getValue()}
            </Link>
          ),
        }),
        col.accessor('policy', {
          header: t('report.policy'),
          cell: (c) => <PolicyTag policy={c.getValue()} parent={parentDomain(c.row.original, all)} />,
        }),
        col.accessor((d) => (d.messages_30d ? ratio(d.compliant_30d, d.messages_30d) : undefined), {
          id: 'pass',
          header: t('reports.dmarcPass'),
          sortUndefined: 'last',
          cell: ({ row: { original: d } }) =>
            d.messages_30d ? (
              <RateBar value={ratio(d.compliant_30d, d.messages_30d)} label={fmtPercent(d.compliant_30d, d.messages_30d)} />
            ) : (
              <span className="text-ink-3">–</span>
            ),
        }),
        col.display({
          id: 'trend',
          header: t('domains.trend'),
          meta: { secondary: true },
          cell: ({ row: { original: d } }) => {
            const rates = dailyPassRates(d)
            if (rates.every((r) => r === null)) return <span className="text-ink-3">–</span>
            const tone = meterTone(ratio(d.compliant_30d, d.messages_30d))
            return (
              <span className={tone === 'good' ? 'text-good' : tone === 'warning' ? 'text-warning' : 'text-critical'}>
                <Sparkline values={rates} label={t('domains.trendLabel', { domain: d.name })} />
              </span>
            )
          },
        }),
        col.accessor('messages_30d', {
          header: t('domains.messages30d'),
          meta: { align: 'end' },
          cell: (c) => fmtNumber(c.getValue()),
        }),
        col.accessor((d) => (d.last_report_at ? Date.parse(d.last_report_at) : undefined), {
          id: 'last_report',
          header: t('domains.lastReport'),
          sortUndefined: 'last',
          cell: ({ row: { original: d } }) => (
            <span className="whitespace-nowrap text-ink-2">{d.last_report_at ? fmtRelative(d.last_report_at) : t('domains.never')}</span>
          ),
        }),
        col.accessor((d) => statusRank(d), {
          id: 'status',
          header: t('topSenders.status'),
          cell: ({ row: { original: d } }) => {
            const st = domainStatus(d)
            return <Badge tone={st.tone}>{st.label}</Badge>
          },
        }),
        col.display({ id: 'actions', cell: ({ row: { original: d } }) => <DomainActions domain={d} />, meta: { className: 'w-12', label: '' } }),
      ]),
    [orgId, all, t],
  )

  return (
    <>
      <PageHeader
        title={t('nav.domains')}
        description={t('domains.description')}
        actions={
          canAdmin && (
            <>
              <Button onClick={() => bulkDialog.open()}>
                <ListPlus /> {t('bulkDomains.open')}
              </Button>
              <Button variant="primary" onClick={() => addDialog.open()}>
                <Plus /> {t('dashboard.start.domainAction')}
              </Button>
            </>
          )
        }
      />
      {!!domains.data?.length && (
        <ListToolbar
          search={<SearchInput label={t('domains.search')} placeholder={t('domains.searchPlaceholder')} value={search} onChange={setSearch} />}
          active={search ? 1 : 0}
          onReset={() => setSearch('')}
          sort={{ options: sortOptions.map((o) => ({ ...o, label: t(o.label) })), value: sorting, onChange: setSorting }}
        />
      )}
      {domains.error && <ErrorBox error={domains.error} />}
      <Card>
        {domains.isPending ? (
          <Spinner />
        ) : domains.data?.length === 0 ? (
          <EmptyState
            icon={<Globe />}
            title={t('domains.empty')}
            action={
              canAdmin && (
                <Button variant="primary" onClick={() => addDialog.open()}>
                  <Plus /> {t('dashboard.start.domainAction')}
                </Button>
              )
            }
          />
        ) : rows.length === 0 ? (
          <EmptyState icon={<Globe />} title={t('domains.noMatch')} />
        ) : (
          <DataTable
            label={t('nav.domains')}
            columns={columns}
            data={rows}
            rowKey={(d) => d.id}
            rowHref={(d) => `/o/${orgId}/domains/${d.id}`}
            sorting={sorting}
            onSortingChange={setSorting}
          />
        )}
      </Card>
      <AddDomainModal open={addDialog.isOpen && canAdmin} onClose={addDialog.close} />
      <BulkDomainsModal open={bulkDialog.isOpen && canAdmin} onClose={bulkDialog.close} />
    </>
  )
}

/** DomainActions is a row's menu: open the domain, its senders, or delete it. */
function DomainActions({ domain: d }: { domain: Domain }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/domains/${d.id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', orgId] }),
  })
  const confirm = useConfirm()
  return (
    <div className="flex justify-end" data-no-row-click>
      <Dropdown
        label={t('domains.actions', { domain: d.name })}
        align="end"
        triggerClassName="grid size-8 place-items-center rounded-md text-ink-3 hover:bg-surface-2 hover:text-ink pointer-coarse:size-11"
        trigger={<MoreHorizontal className="size-4" aria-hidden />}
      >
        {() => (
          <>
            <MenuItem icon={<ArrowRight className="size-4" />} onClick={() => void navigate(`/o/${orgId}/domains/${d.id}`)}>
              {t('domains.open')}
            </MenuItem>
            <MenuItem icon={<Send className="size-4" />} onClick={() => void navigate(`/o/${orgId}/senders?domain=${d.id}`)}>
              {t('domains.viewSenders')}
            </MenuItem>
            {canAdmin && (
              <MenuItem
                icon={<Trash2 className="size-4" />}
                tone="danger"
                onClick={() => {
                  confirm({
                    title: t('confirm.title.deleteDomain'),
                    message: t('domains.deleteConfirm', { domain: d.name }),
                    confirmLabel: t('confirm.delete'),
                    action: () => remove.mutateAsync(),
                  })
                }}
              >
                {t('domains.delete')}
              </MenuItem>
            )}
          </>
        )}
      </Dropdown>
    </div>
  )
}

function AddDomainModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => api.post<Domain>(`${base}/domains`, { name }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['domains', orgId] })
      setName('')
      onClose()
    },
  })
  return (
    <Modal
      open={open}
      onClose={onClose}
      closeOnNavigate={false}
      title={t('dashboard.start.domainAction')}
      footer={
        <>
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" form="add-domain" type="submit" loading={add.isPending}>
            {t('domains.add')}
          </Button>
        </>
      }
    >
      <form
        id="add-domain"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <Field label={t('domains.domainName')}>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={'example.com'} autoFocus required />
        </Field>
        {add.error && <ErrorBox error={add.error} />}
      </form>
    </Modal>
  )
}
