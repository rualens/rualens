import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Globe, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'

import { DataTable, ListToolbar, SearchInput } from '../components/DataTable'
import { Button, Card, EmptyState, ErrorBox, Field, Input, Modal, PageHeader, RateBar, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtNumber, fmtPercent, fmtRelative, ratio } from '../lib/format'
import { useDomains, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { columnHelper } from '../lib/table'
import type { Domain } from '../lib/types'

const col = columnHelper<Domain>()
const sortOptions = [
  { label: 'Messages', sorting: [{ id: 'messages_30d', desc: true }] },
  { label: 'DMARC pass', sorting: [{ id: 'pass', desc: false }] },
  { label: 'Last report', sorting: [{ id: 'last_report', desc: true }] },
  { label: 'Name', sorting: [{ id: 'name', desc: false }] },
]

export default function DomainsPage() {
  const { orgId, canAdmin } = useOrg()
  const domains = useDomains()
  const addDialog = useDialogParam('add')
  const [search, setSearch] = useState('')
  const [sorting, setSorting] = useState(sortOptions[0].sorting)

  const rows = useMemo(() => {
    const q = search.trim().toLowerCase()
    return (domains.data ?? []).filter((d) => !q || d.name.toLowerCase().includes(q))
  }, [domains.data, search])

  const columns = useMemo(
    () =>
      col.columns([
        col.accessor('name', {
          header: 'Domain',
          meta: { primary: true },
          cell: (c) => (
            <Link to={`/o/${orgId}/domains/${c.row.original.id}`} className="font-medium">
              {c.getValue()}
            </Link>
          ),
        }),
        col.accessor((d) => (d.messages_30d ? ratio(d.compliant_30d, d.messages_30d) : undefined), {
          id: 'pass',
          header: 'DMARC pass',
          sortUndefined: 'last',
          cell: ({ row: { original: d } }) =>
            d.messages_30d ? (
              <RateBar value={ratio(d.compliant_30d, d.messages_30d)} label={fmtPercent(d.compliant_30d, d.messages_30d)} />
            ) : (
              <span className="text-ink-3">–</span>
            ),
        }),
        col.accessor('messages_30d', {
          header: 'Messages (30 days)',
          meta: { align: 'end' },
          cell: (c) => fmtNumber(c.getValue()),
        }),
        col.accessor((d) => (d.last_report_at ? Date.parse(d.last_report_at) : undefined), {
          id: 'last_report',
          header: 'Last report',
          sortUndefined: 'last',
          cell: ({ row: { original: d } }) => (
            <span className="whitespace-nowrap text-ink-2">{d.last_report_at ? fmtRelative(d.last_report_at) : 'never'}</span>
          ),
        }),
        ...(canAdmin
          ? [col.display({ id: 'actions', cell: ({ row: { original: d } }) => <DeleteDomain domain={d} />, meta: { className: 'w-12' } })]
          : []),
      ]),
    [orgId, canAdmin],
  )

  return (
    <>
      <PageHeader
        title="Domains"
        description="Domains are added automatically when reports for them arrive. Add them ahead of time to check their DNS. Open a domain for its records and trends."
        actions={
          canAdmin && (
            <Button variant="primary" onClick={() => addDialog.open()}>
              <Plus /> Add domain
            </Button>
          )
        }
      />
      {!!domains.data?.length && (
        <ListToolbar
          search={<SearchInput label="Search domains" placeholder="Search domains…" value={search} onChange={setSearch} />}
          active={search ? 1 : 0}
          onReset={() => setSearch('')}
          sort={{ options: sortOptions, value: sorting, onChange: setSorting }}
        />
      )}
      {domains.error && <ErrorBox error={domains.error} />}
      <Card>
        {domains.isPending ? (
          <Spinner />
        ) : domains.data?.length === 0 ? (
          <EmptyState
            icon={<Globe />}
            title="No domains yet"
            action={
              canAdmin && (
                <Button variant="primary" onClick={() => addDialog.open()}>
                  <Plus /> Add domain
                </Button>
              )
            }
          />
        ) : rows.length === 0 ? (
          <EmptyState icon={<Globe />} title="No matching domains" />
        ) : (
          <DataTable
            label="Domains"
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
    </>
  )
}

function DeleteDomain({ domain: d }: { domain: Domain }) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/domains/${d.id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', orgId] }),
  })
  return (
    <div className="flex justify-end">
      <Button
        size="icon"
        variant="ghost"
        aria-label={`Delete ${d.name}`}
        loading={remove.isPending}
        onClick={() => {
          if (confirm(`Delete ${d.name} and all of its reports? This cannot be undone.`)) remove.mutate()
        }}
      >
        {!remove.isPending && <Trash2 />}
      </Button>
    </div>
  )
}

function AddDomainModal({ open, onClose }: { open: boolean; onClose: () => void }) {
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
      title="Add domain"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" form="add-domain" type="submit" loading={add.isPending}>
            Add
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
        <Field label="Domain name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="example.com" autoFocus required />
        </Field>
        {add.error && <ErrorBox error={add.error} />}
      </form>
    </Modal>
  )
}
