import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Inbox, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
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
  Select,
  Spinner,
  Table,
  Td,
  Th,
} from '../components/ui'
import { api } from '../lib/api'
import { fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { IMAPConfig, Source } from '../lib/types'

export default function SourcesPage() {
  const { orgId, base, canAdmin } = useOrg()
  const [editing, setEditing] = useState<Source | 'new' | null>(null)
  const sources = useQuery({
    queryKey: ['sources', orgId],
    queryFn: () => api.get<Source[]>(`${base}/sources`),
    // Refresh while a fetch is running so its status updates.
    refetchInterval: (q) => (q.state.data?.some((s) => s.running) ? 3000 : false),
  })

  return (
    <>
      <PageHeader
        title="Sources"
        description="Mailboxes that receive your DMARC reports. They are checked periodically for new reports."
        actions={
          canAdmin && (
            <Button variant="primary" onClick={() => setEditing('new')}>
              <Plus className="size-4" /> Add IMAP mailbox
            </Button>
          )
        }
      />
      {sources.error && <ErrorBox error={sources.error} />}
      <Card>
        {sources.isPending ? (
          <Spinner />
        ) : sources.data?.length === 0 ? (
          <EmptyState icon={<Inbox className="size-8" />} title="No sources yet">
            Point the rua= (and optionally ruf=) address of your DMARC records to a mailbox, then add that mailbox here.
            Gmail and Microsoft 365 API connectors are coming next; meanwhile both work over IMAP.
          </EmptyState>
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>Name</Th>
                <Th>Mailbox</Th>
                <Th>Status</Th>
                <Th>Last run</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {sources.data?.map((s) => (
                <SourceRow key={s.id} source={s} onEdit={() => setEditing(s)} />
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      {editing && <SourceModal source={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </>
  )
}

function SourceStatus({ s }: { s: Source }) {
  if (!s.enabled) return <Badge>disabled</Badge>
  if (s.running) return <Badge tone="info">running</Badge>
  if (s.last_status === 'error') return <Badge tone="critical">error</Badge>
  if (s.last_status === 'ok') return <Badge tone="good">ok</Badge>
  return <Badge>pending</Badge>
}

function SourceRow({ source: s, onEdit }: { source: Source; onEdit: () => void }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const invalidate = () => qc.invalidateQueries({ queryKey: ['sources', orgId] })
  const sync = useMutation({ mutationFn: () => api.post(`${base}/sources/${s.id}/sync`), onSuccess: invalidate })
  const remove = useMutation({ mutationFn: () => api.delete(`${base}/sources/${s.id}`), onSuccess: invalidate })
  return (
    <tr className="align-top">
      <Td className="font-medium">{s.name}</Td>
      <Td className="text-xs text-ink-2">
        <div>
          {s.config.username} @ {s.config.host}:{s.config.port}
        </div>
        <div className="text-ink-3">
          {s.config.folder || 'INBOX'}
          {s.config.move_to && ` → ${s.config.move_to}`}
        </div>
      </Td>
      <Td>
        <SourceStatus s={s} />
        {s.last_status === 'error' && s.last_error && (
          <div className="mt-1 max-w-80 text-xs break-words text-critical-ink">{s.last_error}</div>
        )}
      </Td>
      <Td className="text-xs text-ink-2">
        <div>{fmtRelative(s.last_run_at)}</div>
        <div className="text-ink-3">every {Math.round(s.poll_interval_seconds / 60)} min</div>
      </Td>
      <Td className="text-right whitespace-nowrap">
        {canAdmin && (
          <>
            <Button size="sm" onClick={() => sync.mutate()} loading={sync.isPending} disabled={!s.enabled || s.running}>
              <RefreshCw className="size-3.5" /> Sync now
            </Button>
            <Button size="sm" variant="ghost" className="ml-1" onClick={onEdit} aria-label={`Edit ${s.name}`}>
              <Pencil className="size-4" />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              aria-label={`Delete ${s.name}`}
              loading={remove.isPending}
              onClick={() => {
                if (confirm(`Delete source ${s.name}? Reports already imported are kept.`)) remove.mutate()
              }}
            >
              <Trash2 className="size-4" />
            </Button>
          </>
        )}
      </Td>
    </tr>
  )
}

const defaultConfig: IMAPConfig = { host: '', port: 993, security: 'tls', username: '', folder: 'INBOX', move_to: '' }

function SourceModal({ source, onClose }: { source: Source | null; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [name, setName] = useState(source?.name ?? '')
  const [cfg, setCfg] = useState<IMAPConfig>(source ? { ...defaultConfig, ...source.config } : defaultConfig)
  const [password, setPassword] = useState('')
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  // Once created, further submits update the same source.
  const [saved, setSaved] = useState<Source | null>(source)
  const [intervalMin, setIntervalMin] = useState(Math.round((source?.poll_interval_seconds ?? 900) / 60))
  const [testResult, setTestResult] = useState<{ ok: boolean; error?: string } | null>(null)

  const set = <K extends keyof IMAPConfig>(k: K, v: IMAPConfig[K]) => setCfg((c) => ({ ...c, [k]: v }))

  const save = useMutation({
    mutationFn: async () => {
      const body = {
        name,
        config: { ...cfg, port: Number(cfg.port) },
        enabled,
        poll_interval_seconds: intervalMin * 60,
        ...(password || !saved ? { secret: { password } } : {}),
      }
      const s = saved
        ? await api.patch<Source>(`${base}/sources/${saved.id}`, body)
        : await api.post<Source>(`${base}/sources`, { ...body, kind: 'imap' })
      setSaved(s)
      return api.post<{ ok: boolean; error?: string }>(`${base}/sources/${s.id}/test`)
    },
    onSuccess: (result) => {
      void qc.invalidateQueries({ queryKey: ['sources', orgId] })
      if (result.ok) onClose()
      else setTestResult(result)
    },
  })

  return (
    <Modal
      open
      onClose={onClose}
      title={source ? `Edit ${source.name}` : 'Add IMAP mailbox'}
      footer={
        <>
          <Button onClick={onClose}>{testResult ? 'Close' : 'Cancel'}</Button>
          <Button variant="primary" form="source-form" type="submit" loading={save.isPending}>
            Save and test
          </Button>
        </>
      }
    >
      <form
        id="source-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          setTestResult(null)
          save.mutate()
        }}
      >
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="DMARC reports mailbox" required />
        </Field>
        <div className="grid grid-cols-[1fr_6rem] gap-3">
          <Field label="IMAP server">
            <Input value={cfg.host} onChange={(e) => set('host', e.target.value)} placeholder="imap.example.com" required />
          </Field>
          <Field label="Port">
            <Input type="number" value={cfg.port} onChange={(e) => set('port', Number(e.target.value))} required />
          </Field>
        </div>
        <Field label="Security">
          <Select
            className="w-full"
            value={cfg.security}
            onChange={(e) => {
              const security = e.target.value as IMAPConfig['security']
              setCfg((c) => ({ ...c, security, port: security === 'tls' ? 993 : 143 }))
            }}
          >
            <option value="tls">TLS (port 993)</option>
            <option value="starttls">STARTTLS (port 143)</option>
            <option value="none">None (insecure)</option>
          </Select>
        </Field>
        <Field label="Username">
          <Input value={cfg.username} onChange={(e) => set('username', e.target.value)} autoComplete="off" required />
        </Field>
        <Field
          label="Password"
          hint={saved ? 'Leave empty to keep the current password.' : 'For Gmail and Microsoft 365 use an app password.'}
        >
          <Input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
            required={!saved}
          />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Folder">
            <Input value={cfg.folder} onChange={(e) => set('folder', e.target.value)} placeholder="INBOX" />
          </Field>
          <Field label="Move processed to" hint="Optional; created if missing.">
            <Input value={cfg.move_to} onChange={(e) => set('move_to', e.target.value)} placeholder="DMARC/Processed" />
          </Field>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Check every (minutes)">
            <Input
              type="number"
              min={1}
              max={1440}
              value={intervalMin}
              onChange={(e) => setIntervalMin(Number(e.target.value))}
              required
            />
          </Field>
          <label className="mt-6 flex items-center gap-2 text-sm">
            <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
            Enabled
          </label>
        </div>
        <label className="flex items-center gap-2 text-sm text-ink-2">
          <input type="checkbox" checked={!!cfg.skip_tls_verify} onChange={(e) => set('skip_tls_verify', e.target.checked)} />
          Skip TLS certificate verification (self-signed servers only)
        </label>
        {save.error && <ErrorBox error={save.error} />}
        {testResult && !testResult.ok && (
          <ErrorBox error={`Saved, but the connection test failed: ${testResult.error}`} />
        )}
      </form>
    </Modal>
  )
}
