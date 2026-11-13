import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Info, Mail, Pencil, Plus, Send, Trash2, Webhook } from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { alertDescriptions, alertParams, alertTypeLabel } from '../lib/alerts'
import { api } from '../lib/api'
import { fmtRelative } from '../lib/format'
import { useConfig, useOrg } from '../lib/hooks'
import type { AlertRule, ChannelTestResult, NotificationChannel, SavedNotificationChannel } from '../lib/types'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Field, Input, Modal, Select, Spinner, Table, Td, Th } from './ui'

function useChannels() {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['channels', orgId],
    queryFn: () => api.get<NotificationChannel[]>(`${base}/notification-channels`),
  })
}

/** Notice is an informational line paired with an icon. */
function Notice({ children }: { children: ReactNode }) {
  return (
    <p className="flex items-start gap-2 border-b border-line px-4 py-3 text-sm text-ink-2">
      <Info className="mt-0.5 size-4 shrink-0 text-ink-3" aria-hidden />
      <span>{children}</span>
    </p>
  )
}

export function NotificationChannels() {
  const { canAdmin } = useOrg()
  const config = useConfig()
  const channels = useChannels()
  const [editing, setEditing] = useState<NotificationChannel | 'new' | null>(null)

  return (
    <Card>
      <CardHeader
        title="Notification channels"
        description="Where alerts and the weekly digest are sent."
        actions={
          canAdmin && (
            <Button size="sm" onClick={() => setEditing('new')}>
              <Plus className="size-4" /> Add channel
            </Button>
          )
        }
      />
      {!config.features.email && (
        <Notice>
          Email is not configured on this instance, so only webhook channels can be added. Set <code>RUALENS_SMTP_HOST</code>{' '}
          to enable email.
        </Notice>
      )}
      {channels.isPending ? (
        <Spinner />
      ) : channels.error ? (
        <div className="p-4">
          <ErrorBox error={channels.error} />
        </div>
      ) : channels.data.length === 0 ? (
        <EmptyState icon={<Bell className="size-8" />} title="No channels yet">
          Add an email or webhook channel to be notified of alerts. The default alert rules are enabled when the first
          channel is added.
        </EmptyState>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Destination</Th>
              <Th>Last delivery</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {channels.data.map((ch) => (
              <ChannelRow key={ch.id} channel={ch} onEdit={() => setEditing(ch)} />
            ))}
          </tbody>
        </Table>
      )}
      {editing && <ChannelModal channel={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </Card>
  )
}

function DeliveryStatus({ ch }: { ch: NotificationChannel }) {
  if (ch.last_delivery_status === 'none') return <span className="text-xs text-ink-3">never</span>
  return (
    <>
      <Badge tone={ch.last_delivery_status === 'ok' ? 'good' : 'critical'}>
        {ch.last_delivery_status === 'ok' ? 'delivered' : 'failed'}
      </Badge>
      <div className="mt-1 text-xs text-ink-3">{fmtRelative(ch.last_delivery_at)}</div>
      {ch.last_delivery_status === 'error' && ch.last_delivery_error && (
        <div className="mt-1 max-w-72 text-xs break-words text-critical-ink">{ch.last_delivery_error}</div>
      )}
    </>
  )
}

function ChannelRow({ channel: ch, onEdit }: { channel: NotificationChannel; onEdit: () => void }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/notification-channels/${ch.id}`),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
    },
  })
  const test = useMutation({ mutationFn: () => api.post<ChannelTestResult>(`${base}/notification-channels/${ch.id}/test`) })
  const Icon = ch.kind === 'email' ? Mail : Webhook

  return (
    <tr className="align-top">
      <Td>
        <div className="flex items-center gap-2 font-medium">
          <Icon className="size-4 shrink-0 text-ink-3" aria-label={ch.kind} />
          {ch.name}
        </div>
      </Td>
      <Td className="text-xs text-ink-2">
        {ch.kind === 'email' ? (
          <>
            <div className="max-w-72 break-words">{ch.config.recipients.join(', ')}</div>
            {ch.config.digest && <div className="text-ink-3">receives the weekly digest</div>}
          </>
        ) : (
          <div className="max-w-72 font-mono break-all">{ch.config.url}</div>
        )}
      </Td>
      <Td>
        <DeliveryStatus ch={ch} />
      </Td>
      <Td className="text-right whitespace-nowrap">
        {canAdmin && (
          <>
            <Button size="sm" onClick={() => test.mutate()} loading={test.isPending}>
              <Send className="size-3.5" /> Send test
            </Button>
            <Button size="sm" variant="ghost" className="ml-1" onClick={onEdit} aria-label={`Edit ${ch.name}`}>
              <Pencil className="size-4" />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              aria-label={`Delete ${ch.name}`}
              loading={remove.isPending}
              onClick={() => confirm(`Delete channel ${ch.name}?`) && remove.mutate()}
            >
              <Trash2 className="size-4" />
            </Button>
            {test.data && (
              <div className="mt-2 flex justify-end">
                {test.data.ok ? (
                  <Badge tone="good">test sent</Badge>
                ) : (
                  <div className="max-w-72 text-left text-xs break-words whitespace-normal text-critical-ink">
                    Test failed: {test.data.error}
                  </div>
                )}
              </div>
            )}
            {(test.error || remove.error) && (
              <div className="mt-2 text-left whitespace-normal">
                <ErrorBox error={test.error ?? remove.error} />
              </div>
            )}
          </>
        )}
      </Td>
    </tr>
  )
}

const splitRecipients = (s: string) =>
  s
    .split(/[\n,;]+/)
    .map((r) => r.trim())
    .filter(Boolean)

function ChannelModal({ channel, onClose }: { channel: NotificationChannel | null; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const config = useConfig()
  const qc = useQueryClient()
  const [name, setName] = useState(channel?.name ?? '')
  const [kind, setKind] = useState<NotificationChannel['kind']>(channel?.kind ?? (config.features.email ? 'email' : 'webhook'))
  const [recipients, setRecipients] = useState(channel?.kind === 'email' ? channel.config.recipients.join('\n') : '')
  const [digest, setDigest] = useState(channel?.kind === 'email' ? !!channel.config.digest : false)
  const [url, setUrl] = useState(channel?.kind === 'webhook' ? channel.config.url : '')
  const [secret, setSecret] = useState('')
  const [rotate, setRotate] = useState(false)
  // A secret generated by RuaLens is shown once, after saving.
  const [generated, setGenerated] = useState('')

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name,
        config: kind === 'email' ? { recipients: splitRecipients(recipients), digest } : { url },
        ...(kind === 'webhook' && secret ? { secret: { signing_secret: secret } } : {}),
        ...(rotate && !secret ? { rotate_secret: true } : {}),
      }
      return channel
        ? api.patch<SavedNotificationChannel>(`${base}/notification-channels/${channel.id}`, body)
        : api.post<SavedNotificationChannel>(`${base}/notification-channels`, { ...body, kind })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
      if (saved.signing_secret) setGenerated(saved.signing_secret)
      else onClose()
    },
  })

  if (generated) {
    return (
      <Modal open onClose={onClose} title="Signing secret" footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
        <div className="space-y-3 text-sm">
          <p>
            Deliveries to this webhook are signed with this secret. Copy it now and configure it on the receiver: it is not
            shown again.
          </p>
          <Input readOnly value={generated} className="w-full font-mono" onFocus={(e) => e.target.select()} />
          <p className="text-xs text-ink-3">The X-RuaLens-Signature header is an HMAC-SHA256 of the timestamp and the body.</p>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={channel ? `Edit ${channel.name}` : 'Add notification channel'}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" form="channel-form" type="submit" loading={save.isPending}>
            Save
          </Button>
        </>
      }
    >
      <form
        id="channel-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        {!channel && (
          <Field label="Type">
            <Select className="w-full" value={kind} onChange={(e) => setKind(e.target.value as NotificationChannel['kind'])}>
              <option value="email" disabled={!config.features.email}>
                Email{config.features.email ? '' : ' (not configured on this instance)'}
              </option>
              <option value="webhook">Webhook</option>
            </Select>
          </Field>
        )}
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={kind === 'email' ? 'Ops team' : 'Incident webhook'} required maxLength={100} />
        </Field>
        {kind === 'email' ? (
          <>
            <Field label="Recipients" hint="One address per line, up to 20.">
              <textarea
                className="block min-h-24 w-full rounded-md border border-line bg-surface px-3 py-2 text-sm text-ink focus-visible:outline-2 focus-visible:outline-accent"
                value={recipients}
                onChange={(e) => setRecipients(e.target.value)}
                placeholder="dmarc@example.com"
                required
              />
            </Field>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={digest} onChange={(e) => setDigest(e.target.checked)} />
              Send the weekly digest to this channel
            </label>
          </>
        ) : (
          <>
            <Field label="URL" hint="RuaLens sends a signed POST request for each alert.">
              <Input type="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://hooks.example.com/rualens" required />
            </Field>
            <Field
              label="Signing secret"
              hint={channel ? 'Leave empty to keep the current secret.' : 'Leave empty to have RuaLens generate one.'}
            >
              <Input
                type="password"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                minLength={16}
                maxLength={256}
                autoComplete="new-password"
              />
            </Field>
            {channel && (
              <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={rotate} disabled={!!secret} onChange={(e) => setRotate(e.target.checked)} />
                Generate a new secret
              </label>
            )}
          </>
        )}
        {save.error && <ErrorBox error={save.error} />}
      </form>
    </Modal>
  )
}

export function AlertRules() {
  const { orgId, base } = useOrg()
  const channels = useChannels()
  const rules = useQuery({ queryKey: ['alert-rules', orgId], queryFn: () => api.get<AlertRule[]>(`${base}/alert-rules`) })

  return (
    <Card>
      <CardHeader title="Alert rules" description="Which alerts are raised, their thresholds and the channels they notify." />
      {rules.isPending || channels.isPending ? (
        <Spinner />
      ) : rules.error || channels.error ? (
        <div className="p-4">
          <ErrorBox error={rules.error ?? channels.error} />
        </div>
      ) : (
        <ul className="divide-y divide-line">
          {rules.data.map((r) => (
            <RuleRow key={`${r.type}-${r.updated_at}`} rule={r} channels={channels.data} />
          ))}
        </ul>
      )}
    </Card>
  )
}

function RuleRow({ rule, channels }: { rule: AlertRule; channels: NotificationChannel[] }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const [enabled, setEnabled] = useState(rule.enabled)
  const [params, setParams] = useState<Record<string, number>>(rule.params as Record<string, number>)
  const [channelIds, setChannelIds] = useState(rule.channel_ids)
  const fields = alertParams[rule.type] ?? []

  const dirty =
    enabled !== rule.enabled ||
    fields.some((f) => params[f.key] !== (rule.params as Record<string, number>)[f.key]) ||
    [...channelIds].sort().join() !== [...rule.channel_ids].sort().join()
  const save = useMutation({
    mutationFn: () => api.patch<AlertRule>(`${base}/alert-rules/${rule.type}`, { enabled, params, channel_ids: channelIds }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-rules', orgId] }),
  })
  const toggleChannel = (id: string, on: boolean) =>
    setChannelIds((ids) => (on ? [...ids, id] : ids.filter((x) => x !== id)))

  return (
    <li className="px-4 py-4">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
        className="space-y-3"
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <label className="flex items-start gap-2.5">
            <input
              type="checkbox"
              className="mt-1"
              checked={enabled}
              disabled={!canAdmin}
              onChange={(e) => setEnabled(e.target.checked)}
            />
            <span>
              <span className="block text-sm font-medium">{alertTypeLabel(rule.type)}</span>
              <span className="block text-xs text-ink-3">{alertDescriptions[rule.type]}</span>
            </span>
          </label>
          <Badge tone={enabled ? 'good' : 'neutral'}>{enabled ? 'enabled' : 'disabled'}</Badge>
        </div>
        <div className="flex flex-wrap gap-3 pl-6">
          {fields.map((f) => (
            <div key={f.key} className="w-56">
              <Field label={f.label}>
                <Input
                  type="number"
                  min={f.min}
                  max={f.max}
                  value={params[f.key] ?? ''}
                  disabled={!canAdmin}
                  required
                  onChange={(e) => setParams((p) => ({ ...p, [f.key]: Number(e.target.value) }))}
                />
              </Field>
            </div>
          ))}
        </div>
        <fieldset className="pl-6">
          <legend className="mb-1 text-xs font-medium text-ink-2">Notify</legend>
          {channels.length === 0 ? (
            <p className="text-xs text-ink-3">No channels yet: alerts are only listed on the alerts page.</p>
          ) : (
            <div className="flex flex-wrap gap-x-4 gap-y-1">
              {channels.map((ch) => (
                <label key={ch.id} className="flex items-center gap-1.5 text-sm">
                  <input
                    type="checkbox"
                    checked={channelIds.includes(ch.id)}
                    disabled={!canAdmin}
                    onChange={(e) => toggleChannel(ch.id, e.target.checked)}
                  />
                  {ch.name}
                </label>
              ))}
            </div>
          )}
        </fieldset>
        {canAdmin && (
          <div className="flex items-center gap-3 pl-6">
            <Button size="sm" type="submit" variant="primary" disabled={!dirty} loading={save.isPending}>
              Save
            </Button>
            {save.error && <ErrorBox error={save.error} />}
          </div>
        )}
      </form>
    </li>
  )
}
