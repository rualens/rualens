import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Globe, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'

import {
  Badge,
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
  type Tone,
} from '../components/ui'
import { api } from '../lib/api'
import { fmtNumber, fmtPercent, fmtRelative, ratio } from '../lib/format'
import { useDomains, useOrg } from '../lib/hooks'
import type { DNSCheck, DNSRecordCheck, Domain } from '../lib/types'

export default function DomainsPage() {
  const { canAdmin } = useOrg()
  const domains = useDomains()
  const [adding, setAdding] = useState(false)
  const [checking, setChecking] = useState<Domain | null>(null)

  return (
    <>
      <PageHeader
        title="Domains"
        description="Domains are added automatically when reports for them arrive. Add them ahead of time to check their DNS."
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
                <DomainRow key={d.id} domain={d} onCheck={() => setChecking(d)} />
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      <AddDomainModal open={adding} onClose={() => setAdding(false)} />
      <DNSModal domain={checking} onClose={() => setChecking(null)} />
    </>
  )
}

function DomainRow({ domain: d, onCheck }: { domain: Domain; onCheck: () => void }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/domains/${d.id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', orgId] }),
  })
  return (
    <tr>
      <Td className="font-medium">{d.name}</Td>
      <Td className="tabular text-right">{fmtNumber(d.messages_30d)}</Td>
      <Td>
        {d.messages_30d ? (
          <RateBar value={ratio(d.compliant_30d, d.messages_30d)} label={fmtPercent(d.compliant_30d, d.messages_30d)} />
        ) : (
          <span className="text-ink-3">–</span>
        )}
      </Td>
      <Td className="text-ink-2">{d.last_report_at ? fmtRelative(d.last_report_at) : 'never'}</Td>
      <Td className="text-right whitespace-nowrap">
        <Button size="sm" onClick={onCheck}>
          Check DNS
        </Button>
        {canAdmin && (
          <Button
            size="sm"
            variant="ghost"
            className="ml-1"
            aria-label={`Delete ${d.name}`}
            loading={remove.isPending}
            onClick={() => {
              if (confirm(`Delete ${d.name} and all of its reports? This cannot be undone.`)) remove.mutate()
            }}
          >
            <Trash2 className="size-4" />
          </Button>
        )}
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

const severityTone: Record<string, Tone> = { error: 'critical', warning: 'warning', info: 'info' }

function DNSModal({ domain, onClose }: { domain: Domain | null; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const check = useQuery({
    queryKey: ['dns', orgId, domain?.id],
    queryFn: () => api.get<DNSCheck>(`${base}/domains/${domain!.id}/dns`),
    enabled: !!domain,
    staleTime: 0,
  })
  return (
    <Modal open={!!domain} onClose={onClose} title={`DNS check: ${domain?.name ?? ''}`}>
      {check.isFetching ? (
        <Spinner label="Looking up records…" />
      ) : check.error ? (
        <ErrorBox error={check.error} />
      ) : (
        check.data && (
          <div className="space-y-5">
            <RecordSection title="DMARC" name={`_dmarc.${check.data.domain}`} rec={check.data.dmarc} />
            <RecordSection title="SPF" name={check.data.domain} rec={check.data.spf} />
          </div>
        )
      )}
    </Modal>
  )
}

function RecordSection({ title, name, rec }: { title: string; name: string; rec: DNSRecordCheck }) {
  return (
    <section>
      <div className="mb-2 flex items-center justify-between">
        <h3 className="text-sm font-semibold">{title}</h3>
        {rec.findings.length === 0 ? (
          <Badge tone="good">OK</Badge>
        ) : (
          <span className="text-xs text-ink-3">{rec.findings.length} findings</span>
        )}
      </div>
      <p className="mb-1 text-xs text-ink-3">TXT {name}</p>
      {rec.records.map((r) => (
        <pre key={r} className="mb-2 overflow-x-auto rounded-md bg-surface-2 p-2 font-mono text-xs whitespace-pre-wrap break-all">
          {r}
        </pre>
      ))}
      <ul className="space-y-1.5">
        {rec.findings.map((f) => (
          <li key={f.message} className="flex items-start gap-2 text-sm">
            <Badge tone={severityTone[f.severity]}>{f.severity}</Badge>
            <span className="text-ink-2">{f.message}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
