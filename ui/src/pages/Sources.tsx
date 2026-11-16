import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, ChevronDown, Inbox, Pencil, Plus, RefreshCw, Trash2, Upload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'

import {
  Badge,
  Button,
  Card,
  Dropdown,
  EmptyState,
  ErrorBox,
  Field,
  Input,
  MenuItem,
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
import { useConfig, useOrg } from '../lib/hooks'
import { useDialogParam } from '../lib/navigation'
import { sourceKindLabels, startOAuth } from '../lib/sources'
import type { GmailConfig, GmailSource, GraphConfig, GraphSource, IMAPConfig, IMAPSource, Source } from '../lib/types'

type Editing = Source | { new: Source['kind'] }

export default function SourcesPage() {
  const { orgId, base, canAdmin } = useOrg()
  const kinds = useConfig().features.source_kinds as Source['kind'][]
  const [editingState, setEditing] = useState<Editing | null>(null)
  // The command palette links here with ?add=<kind>.
  const addParam = useDialogParam('add')
  const importDialog = useDialogParam('import')
  const addKind = kinds.find((k) => k === addParam.value)
  const editing = editingState ?? (canAdmin && addKind ? { new: addKind } : null)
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
            <>
              <Button onClick={() => importDialog.open()}>
                <Upload aria-hidden /> Import files
              </Button>
              {kinds.length > 1 ? (
                <Dropdown
                  label="Add source"
                  align="end"
                  triggerClassName="h-9 bg-accent px-3.5 font-medium text-accent-ink hover:opacity-85"
                  trigger={
                    <>
                      <Plus className="size-4" /> Add source <ChevronDown className="size-4" />
                    </>
                  }
                >
                  {(close) =>
                    kinds.map((k) => (
                      <MenuItem
                        key={k}
                        onClick={() => {
                          close()
                          setEditing({ new: k })
                        }}
                      >
                        {sourceKindLabels[k]}
                      </MenuItem>
                    ))
                  }
                </Dropdown>
              ) : (
                <Button variant="primary" onClick={() => setEditing({ new: 'imap' })}>
                  <Plus className="size-4" /> Add IMAP mailbox
                </Button>
              )}
            </>
          )
        }
      />
      <OAuthResult />
      {sources.error && <ErrorBox error={sources.error} />}
      <Card>
        {sources.isPending ? (
          <Spinner />
        ) : sources.data?.length === 0 ? (
          <EmptyState icon={<Inbox className="size-8" />} title="No sources yet">
            Point the rua= (and optionally ruf=) address of your DMARC records to a mailbox, then add that mailbox here.
            {!kinds.includes('msgraph') && ' Microsoft 365 mailboxes also work over IMAP.'}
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
      {editing && (
        <SourceModal
          editing={editing}
          onClose={() => {
            setEditing(null)
            if (addParam.isOpen) addParam.close()
          }}
        />
      )}
    </>
  )
}

function SourceModal({ editing, onClose }: { editing: Editing; onClose: () => void }) {
  const kind = 'new' in editing ? editing.new : editing.kind
  const source = 'new' in editing ? null : editing
  if (kind === 'imap') return <IMAPSourceModal source={source as IMAPSource | null} onClose={onClose} />
  return <OAuthSourceModal kind={kind} source={source as GraphSource | GmailSource | null} onClose={onClose} />
}

/** OAuthResult reports the outcome of a provider authorization, then clears it from the URL. */
function OAuthResult() {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [params, setParams] = useSearchParams()
  // Read once: the parameters are removed from the URL below.
  const [result] = useState(() => ({ connected: params.get('oauth_connected'), error: params.get('oauth_error') }))

  useEffect(() => {
    const connected = params.get('oauth_connected')
    if (!connected && !params.has('oauth_error')) return
    const p = new URLSearchParams(params)
    p.delete('oauth_connected')
    p.delete('oauth_error')
    setParams(p, { replace: true })
    if (connected) {
      // Start the first sync instead of waiting for the scheduler.
      void api
        .post(`${base}/sources/${connected}/sync`)
        .catch(() => {})
        .then(() => qc.invalidateQueries({ queryKey: ['sources', orgId] }))
    }
  }, [params, setParams, base, orgId, qc])

  if (result.error) {
    return (
      <div className="mb-4">
        <ErrorBox error={`The mailbox was not connected: ${result.error}`} />
      </div>
    )
  }
  if (!result.connected) return null
  return (
    <p role="status" className="mb-4 flex items-start gap-2 rounded-md border border-line bg-surface p-3 text-sm">
      <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
      <span>Mailbox connected. The first sync has started.</span>
    </p>
  )
}

function SourceStatus({ s }: { s: Source }) {
  if (!s.enabled) return <Badge>disabled</Badge>
  if (s.needs_reconnect) return <Badge tone="warning">reconnect needed</Badge>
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
  const reconnect = useMutation({ mutationFn: () => startOAuth(base, s.kind, { source_id: s.id }) })
  return (
    <tr className="align-top">
      <Td className="font-medium">{s.name}</Td>
      <Td className="text-xs text-ink-2">
        <SourceMailbox s={s} />
      </Td>
      <Td>
        <SourceStatus s={s} />
        {s.last_status === 'error' && s.last_error && (
          <div className="mt-1 max-w-80 text-xs break-words text-critical-ink">{s.last_error}</div>
        )}
        {reconnect.error && <div className="mt-1 max-w-80 text-xs text-critical-ink">{reconnect.error.message}</div>}
      </Td>
      <Td className="text-xs text-ink-2">
        <div>{fmtRelative(s.last_run_at)}</div>
        <div className="text-ink-3">every {Math.round(s.poll_interval_seconds / 60)} min</div>
      </Td>
      <Td className="text-right whitespace-nowrap">
        {canAdmin && (
          <>
            {s.needs_reconnect && s.kind !== 'imap' ? (
              <Button size="sm" variant="primary" onClick={() => reconnect.mutate()} loading={reconnect.isPending}>
                <RefreshCw className="size-3.5" /> Reconnect
              </Button>
            ) : (
              <Button size="sm" onClick={() => sync.mutate()} loading={sync.isPending} disabled={!s.enabled || s.running}>
                <RefreshCw className="size-3.5" /> Sync now
              </Button>
            )}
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

function SourceMailbox({ s }: { s: Source }) {
  if (s.kind === 'imap') {
    return (
      <>
        <div>
          {s.config.username} @ {s.config.host}:{s.config.port}
        </div>
        <div className="text-ink-3">
          {s.config.folder || 'INBOX'}
          {s.config.move_to && ` → ${s.config.move_to}`}
        </div>
        <MessageOptionsSummary cfg={s.config} />
      </>
    )
  }
  if (s.kind === 'msgraph') {
    return (
      <>
        <div>Microsoft 365 · {s.config.mailbox || 'signed-in account'}</div>
        <div className="text-ink-3">
          {s.config.folder || 'Inbox'}
          {s.config.move_to && ` → ${s.config.move_to}`}
        </div>
        <MessageOptionsSummary cfg={s.config} />
      </>
    )
  }
  return (
    <>
      <div>Gmail</div>
      <div className="text-ink-3">
        {s.config.label || 'INBOX'}
        {s.config.move_to && ` → ${s.config.move_to}`}
      </div>
      <MessageOptionsSummary cfg={s.config} />
    </>
  )
}

type MessageHandling = Pick<IMAPConfig, 'mark_read' | 'delete_non_reports'>

function MessageOptionsSummary({ cfg }: { cfg: MessageHandling }) {
  const opts = [cfg.mark_read && 'marked as read', cfg.delete_non_reports && 'other messages deleted'].filter(Boolean)
  if (opts.length === 0) return null
  return <div className="text-ink-3">{opts.join(' · ')}</div>
}

/** MessageOptions edits what happens to messages after they are processed. */
function MessageOptions({
  cfg,
  set,
  deleteHint,
}: {
  cfg: MessageHandling
  set: <K extends keyof MessageHandling>(k: K, v: MessageHandling[K]) => void
  deleteHint: string
}) {
  return (
    <fieldset className="space-y-2">
      <legend className="mb-1 text-sm font-medium">After processing</legend>
      <p className="text-xs text-ink-3">
        Only messages containing a DMARC report are moved. A report that cannot be read is always left in place.
      </p>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={!!cfg.mark_read} onChange={(e) => set('mark_read', e.target.checked)} />
        Mark processed messages as read
      </label>
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1"
          checked={!!cfg.delete_non_reports}
          onChange={(e) => set('delete_non_reports', e.target.checked)}
        />
        <span>
          Delete messages without reports
          <span className="block text-xs text-ink-3">
            Bounces, replies and other mail sent to the report address. {deleteHint}
          </span>
        </span>
      </label>
    </fieldset>
  )
}

const defaultConfig: IMAPConfig = { host: '', port: 993, security: 'tls', username: '', folder: 'INBOX', move_to: '' }

function IMAPSourceModal({ source, onClose }: { source: IMAPSource | null; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [name, setName] = useState(source?.name ?? '')
  const [cfg, setCfg] = useState<IMAPConfig>(source ? { ...defaultConfig, ...source.config } : defaultConfig)
  const [password, setPassword] = useState('')
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  // Once created, further submits update the same source.
  const [saved, setSaved] = useState<IMAPSource | null>(source)
  const [intervalMin, setIntervalMin] = useState(Math.round((source?.poll_interval_seconds ?? 86400) / 60))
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
        ? await api.patch<IMAPSource>(`${base}/sources/${saved.id}`, body)
        : await api.post<IMAPSource>(`${base}/sources`, { ...body, kind: 'imap' })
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
          hint={saved ? 'Leave empty to keep the current password.' : 'For Gmail use an app password.'}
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
          <Field label="Move reports to" hint="Optional; created if missing.">
            <Input value={cfg.move_to} onChange={(e) => set('move_to', e.target.value)} placeholder="DMARC/Processed" />
          </Field>
        </div>
        <MessageOptions cfg={cfg} set={set} deleteHint="They are deleted permanently." />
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

type OAuthKind = 'msgraph' | 'gmail'
type OAuthConfig = GraphConfig & GmailConfig

const oauthDefaults: Record<OAuthKind, OAuthConfig> = {
  msgraph: { mailbox: '', folder: 'Inbox', move_to: '' },
  gmail: { label: 'INBOX', move_to: '' },
}

const oauthProviders: Record<OAuthKind, { name: string; title: string; deleteHint: string; access: string }> = {
  msgraph: {
    name: 'Microsoft',
    title: 'Add Microsoft 365 mailbox',
    deleteHint: 'They go to Deleted Items.',
    access: 'read and move messages in the mailbox',
  },
  gmail: {
    name: 'Google',
    title: 'Add Gmail mailbox',
    deleteHint: 'They go to the Trash.',
    access: 'read, label and trash messages in the mailbox',
  },
}

/** OAuthSourceModal creates a mailbox source through the provider's sign-in, or edits one. */
function OAuthSourceModal({
  kind,
  source,
  onClose,
}: {
  kind: OAuthKind
  source: GraphSource | GmailSource | null
  onClose: () => void
}) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const provider = oauthProviders[kind]
  const [name, setName] = useState(source?.name ?? '')
  const [cfg, setCfg] = useState<OAuthConfig>({ ...oauthDefaults[kind], ...source?.config })
  const [enabled, setEnabled] = useState(source?.enabled ?? true)
  const [intervalMin, setIntervalMin] = useState(Math.round((source?.poll_interval_seconds ?? 86400) / 60))
  const [testResult, setTestResult] = useState<{ ok: boolean; error?: string } | null>(null)

  const set = <K extends keyof OAuthConfig>(k: K, v: OAuthConfig[K]) => setCfg((c) => ({ ...c, [k]: v }))
  const trimmed = (v?: string) => v?.trim()
  const config: OAuthConfig =
    kind === 'msgraph'
      ? {
          mailbox: trimmed(cfg.mailbox),
          folder: trimmed(cfg.folder),
          move_to: trimmed(cfg.move_to),
          mark_read: cfg.mark_read,
          delete_non_reports: cfg.delete_non_reports,
        }
      : {
          label: trimmed(cfg.label),
          move_to: trimmed(cfg.move_to),
          mark_read: cfg.mark_read,
          delete_non_reports: cfg.delete_non_reports,
        }
  // Reading a Microsoft 365 shared mailbox needs an extra permission, granted by signing in again.
  const needsConsent = kind === 'msgraph' && !!source && !(source as GraphSource).config.mailbox && !!config.mailbox

  const save = useMutation({
    mutationFn: async () => {
      if (!source) {
        await startOAuth(base, kind, { name, config: { ...config }, poll_interval_seconds: intervalMin * 60 })
        return null
      }
      await api.patch(`${base}/sources/${source.id}`, { name, config, enabled, poll_interval_seconds: intervalMin * 60 })
      if (needsConsent) {
        await startOAuth(base, kind, { source_id: source.id })
        return null
      }
      return api.post<{ ok: boolean; error?: string }>(`${base}/sources/${source.id}/test`)
    },
    onSuccess: (result) => {
      void qc.invalidateQueries({ queryKey: ['sources', orgId] })
      if (result?.ok) onClose()
      else if (result) setTestResult(result)
    },
  })
  const reconnect = useMutation({ mutationFn: () => startOAuth(base, kind, { source_id: source!.id }) })

  return (
    <Modal
      open
      onClose={onClose}
      title={source ? `Edit ${source.name}` : provider.title}
      footer={
        <>
          {source && (
            <Button className="mr-auto" onClick={() => reconnect.mutate()} loading={reconnect.isPending}>
              <RefreshCw className="size-4" /> Reconnect
            </Button>
          )}
          <Button onClick={onClose}>{testResult ? 'Close' : 'Cancel'}</Button>
          <Button variant="primary" form="oauth-source-form" type="submit" loading={save.isPending}>
            {source && !needsConsent ? 'Save and test' : `Continue with ${provider.name}`}
          </Button>
        </>
      }
    >
      <form
        id="oauth-source-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          setTestResult(null)
          save.mutate()
        }}
      >
        {!source && (
          <p className="text-sm text-ink-2">
            You will sign in with {provider.name} and allow RuaLens to {provider.access}.
          </p>
        )}
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="DMARC reports mailbox" required />
        </Field>
        {kind === 'msgraph' ? (
          <>
            <Field
              label="Shared mailbox"
              hint={
                needsConsent
                  ? 'Reading a shared mailbox needs your consent again: you will be sent to Microsoft.'
                  : 'Optional. Leave empty to read the mailbox of the account you sign in with.'
              }
            >
              <Input
                type="email"
                value={cfg.mailbox}
                onChange={(e) => set('mailbox', e.target.value)}
                placeholder="dmarc@example.com"
                autoComplete="off"
              />
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Folder" hint="A path such as Inbox/DMARC.">
                <Input value={cfg.folder} onChange={(e) => set('folder', e.target.value)} placeholder="Inbox" />
              </Field>
              <Field label="Move reports to" hint="Optional; created if missing.">
                <Input
                  value={cfg.move_to}
                  onChange={(e) => set('move_to', e.target.value)}
                  placeholder="DMARC/Processed"
                />
              </Field>
            </div>
          </>
        ) : (
          <div className="grid grid-cols-2 gap-3">
            <Field label="Label" hint="Tip: a Gmail filter can label incoming reports.">
              <Input value={cfg.label} onChange={(e) => set('label', e.target.value)} placeholder="INBOX" />
            </Field>
            <Field label="Move reports to label" hint="Optional; replaces the label, created if missing.">
              <Input value={cfg.move_to} onChange={(e) => set('move_to', e.target.value)} placeholder="DMARC/Processed" />
            </Field>
          </div>
        )}
        <MessageOptions cfg={cfg} set={set} deleteHint={provider.deleteHint} />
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
          {source && (
            <label className="mt-6 flex items-center gap-2 text-sm">
              <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
              Enabled
            </label>
          )}
        </div>
        {save.error && <ErrorBox error={save.error} />}
        {reconnect.error && <ErrorBox error={reconnect.error} />}
        {testResult && !testResult.ok && (
          <ErrorBox error={`Saved, but the connection test failed: ${testResult.error}`} />
        )}
      </form>
    </Modal>
  )
}
