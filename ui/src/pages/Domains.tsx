import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Globe, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'

import {
  Button,
  Card,
  EmptyState,
  ErrorBox,
  Field,
  Input,
  Modal,
  PageHeader,
  RateBar,
  Spinner,
  Table,
  Td,
  Th,
} from '../components/ui'
import { api } from '../lib/api'
import { fmtNumber, fmtPercent, fmtRelative, ratio } from '../lib/format'
import { useDomains, useOrg } from '../lib/hooks'
import type { Domain } from '../lib/types'

export default function DomainsPage() {
  const { canAdmin } = useOrg()
  const domains = useDomains()
  const [adding, setAdding] = useState(false)

  return (
    <>
      <PageHeader
        title="Domains"
        description="Domains are added automatically when reports for them arrive. Add them ahead of time to check their DNS. Open a domain for its records and trends."
        actions={
          canAdmin && (
            <Button variant="primary" onClick={() => setAdding(true)}>
              <Plus className="size-4" /> Add domain
            </Button>
          )
        }
      />
      {domains.error && <ErrorBox error={domains.error} />}
      <Card>
        {domains.isPending ? (
          <Spinner />
        ) : domains.data?.length === 0 ? (
          <EmptyState icon={<Globe className="size-8" />} title="No domains yet" />
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>Domain</Th>
                <Th className="text-right">Messages (30 days)</Th>
                <Th>DMARC pass</Th>
                <Th>Last report</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {domains.data?.map((d) => (
                <DomainRow key={d.id} domain={d} />
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      <AddDomainModal open={adding} onClose={() => setAdding(false)} />
    </>
  )
}

function DomainRow({ domain: d }: { domain: Domain }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/domains/${d.id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', orgId] }),
  })
  return (
    <tr>
      <Td className="font-medium">
        <Link to={`/o/${orgId}/domains/${d.id}`} className="hover:underline">
          {d.name}
        </Link>
      </Td>
      <Td className="tabular text-right">{fmtNumber(d.messages_30d)}</Td>
      <Td>
        {d.messages_30d ? (
          <RateBar value={ratio(d.compliant_30d, d.messages_30d)} label={fmtPercent(d.compliant_30d, d.messages_30d)} />
        ) : (
          <span className="text-ink-3">–</span>
        )}
      </Td>
      <Td className="text-ink-2">{d.last_report_at ? fmtRelative(d.last_report_at) : 'never'}</Td>
      <Td>
        <div className="flex items-center justify-end gap-1">
          {canAdmin && (
            <Button
              size="sm"
              variant="ghost"
              aria-label={`Delete ${d.name}`}
              loading={remove.isPending}
              onClick={() => {
                if (confirm(`Delete ${d.name} and all of its reports? This cannot be undone.`)) remove.mutate()
              }}
            >
              <Trash2 className="size-4" />
            </Button>
          )}
          <Link to={`/o/${orgId}/domains/${d.id}`} aria-label={`Open ${d.name}`} className="p-1 text-ink-3 hover:text-ink">
            <ChevronRight className="size-4" />
          </Link>
        </div>
      </Td>
    </tr>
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
