import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Bell, Info, KeyRound, Mail, Pencil, Plus, Send, Trash2, Webhook, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { alertDescription, alertParams, alertTypeLabel } from '../lib/alerts'
import { api } from '../lib/api'
import { fmtRelative } from '../lib/format'
import { useConfig, useOrg } from '../lib/hooks'
import i18n from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import type { AlertRule, ChannelTestResult, NotificationChannel, SavedNotificationChannel } from '../lib/types'
import { CopyButton } from './CopyButton'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Field, Input, Modal, Spinner, Table, Td, Th } from './ui'
import { Checkbox } from './ui/checkbox'
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader } from './ui/sheet'
import { Switch } from './ui/switch'

function useChannels() {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['channels', orgId],
    queryFn: () => api.get<NotificationChannel[]>(`${base}/notification-channels`),
  })
}

/** Notice is a warning line paired with an icon. */
function Notice({ children }: { children: ReactNode }) {
  return (
    <p className="mx-5 mb-4 flex items-start gap-2 rounded-md bg-warning-soft px-3 py-2.5 text-sm text-warning-ink">
      <Info className="mt-0.5 size-4 shrink-0" aria-hidden />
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
              <Th>Channel</Th>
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
      toast.success(`${ch.name} deleted`)
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
    },
    onError: (e) => toast.error(e.message),
  })
  const test = useMutation({
    mutationFn: () => api.post<ChannelTestResult>(`${base}/notification-channels/${ch.id}/test`),
    onSuccess: (r) => (r.ok ? toast.success(`Test sent to ${ch.name}`) : toast.error(`Test to ${ch.name} failed: ${r.error}`)),
    onError: (e) => toast.error(e.message),
  })
  const Icon = ch.kind === 'email' ? Mail : Webhook

  return (
    <tr className="align-top">
      <Td>
        <div className="flex items-center gap-2 font-medium">
          <Icon className="size-4 shrink-0 text-ink-3" aria-label={ch.kind} />
          {ch.name}
        </div>
        <div className="mt-0.5 text-xs text-ink-3">
          {ch.kind === 'email' ? (
            <>
              <div className="max-w-80 [overflow-wrap:anywhere]">{ch.config.recipients.join(', ')}</div>
              {ch.config.digest && <div>Receives the weekly digest</div>}
            </>
          ) : (
            <div className="max-w-80 font-mono [overflow-wrap:anywhere]">{ch.config.url}</div>
          )}
        </div>
      </Td>
      <Td>
        <DeliveryStatus ch={ch} />
      </Td>
      <Td className="text-right whitespace-nowrap">
        {canAdmin && (
          <>
            <Button size="sm" onClick={() => test.mutate()} loading={test.isPending}>
              <Send className="size-3.5" aria-hidden /> Send test
            </Button>
            <Button size="sm" variant="ghost" className="ml-1" onClick={onEdit} aria-label={`Edit ${ch.name}`}>
              <Pencil className="size-4" aria-hidden />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              aria-label={`Delete ${ch.name}`}
              loading={remove.isPending}
              onClick={() =>
                confirm(`Delete ${ch.name}? Alert rules stop notifying it. Alerts stay on the alerts page.`) && remove.mutate()
              }
            >
              <Trash2 className="size-4" aria-hidden />
            </Button>
          </>
        )}
      </Td>
    </tr>
  )
}

const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/** RecipientsInput edits email addresses as chips: type one and press Enter, comma or space. */
function RecipientsInput({ value, onChange }: { value: string[]; onChange: (v: string[]) => void }) {
  const [draft, setDraft] = useState('')
  const add = (raw: string) => {
    const next = raw
      .split(/[\s,;]+/)
      .map((r) => r.trim())
      .filter((r) => r && !value.includes(r))
    if (next.length) onChange([...value, ...next].slice(0, 20))
    setDraft('')
  }
  return (
    <div className="flex min-h-10 flex-wrap items-center gap-1.5 rounded-md border border-line bg-surface p-1.5 focus-within:outline-2 focus-within:outline-accent">
      {value.map((r) => (
        <span
          key={r}
          className={clsx(
            'inline-flex h-7 max-w-full items-center gap-1 rounded-full pr-1 pl-2.5 text-xs',
            emailPattern.test(r) ? 'bg-surface-2' : 'bg-critical-soft text-critical-ink',
          )}
          title={emailPattern.test(r) ? undefined : 'Not a valid email address'}
        >
          <span className="truncate">{r}</span>
          <button
            type="button"
            className="grid size-5 place-items-center rounded-full text-ink-3 hover:text-ink"
            aria-label={`Remove ${r}`}
            onClick={() => onChange(value.filter((x) => x !== r))}
          >
            <X className="size-3.5" aria-hidden />
          </button>
        </span>
      ))}
      <input
        aria-label="Add a recipient"
        className="h-7 min-w-40 flex-1 bg-transparent px-1.5 text-sm outline-none"
        placeholder={value.length ? 'Add another' : 'dmarc@example.com'}
        value={draft}
        onChange={(e) => (/[\s,;]$/.test(e.target.value) ? add(e.target.value) : setDraft(e.target.value))}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && draft) {
            e.preventDefault()
            add(draft)
          } else if (e.key === 'Backspace' && !draft && value.length) onChange(value.slice(0, -1))
        }}
        onBlur={() => draft && add(draft)}
        onPaste={(e) => {
          e.preventDefault()
          add(draft + e.clipboardData.getData('text'))
        }}
      />
    </div>
  )
}

/** randomSecret returns 32 random bytes as hex, for a webhook signing secret. */
function randomSecret(): string {
  const b = crypto.getRandomValues(new Uint8Array(32))
  return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
}

function ChannelModal({ channel, onClose }: { channel: NotificationChannel | null; onClose: () => void }) {
  const { orgId, base } = useOrg()
  const config = useConfig()
  const qc = useQueryClient()
  const [name, setName] = useState(channel?.name ?? '')
  const [kind, setKind] = useState<NotificationChannel['kind']>(channel?.kind ?? (config.features.email ? 'email' : 'webhook'))
  const [recipients, setRecipients] = useState<string[]>(channel?.kind === 'email' ? channel.config.recipients : [])
  const [digest, setDigest] = useState(channel?.kind === 'email' ? !!channel.config.digest : true)
  const [url, setUrl] = useState(channel?.kind === 'webhook' ? channel.config.url : '')
  const [secret, setSecret] = useState('')
  // A secret generated by the server is shown once, after saving.
  const [generated, setGenerated] = useState('')
  const invalid = kind === 'email' && (recipients.length === 0 || recipients.some((r) => !emailPattern.test(r)))

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name,
        config: kind === 'email' ? { recipients, digest } : { url },
        ...(kind === 'webhook' && secret ? { secret: { signing_secret: secret } } : {}),
      }
      return channel
        ? api.patch<SavedNotificationChannel>(`${base}/notification-channels/${channel.id}`, body)
        : api.post<SavedNotificationChannel>(`${base}/notification-channels`, { ...body, kind })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
      toast.success(channel ? 'Channel saved' : 'Channel added')
      if (saved.signing_secret) setGenerated(saved.signing_secret)
      else onClose()
    },
  })

  if (generated) {
    return (
      <Modal open onClose={onClose} title="Signing secret" footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
        <div className="space-y-3 text-sm">
          <p>Deliveries to this webhook are signed with this secret. Copy it now and configure it on the receiver: it is not shown again.</p>
          <div className="flex items-center gap-2">
            <Input readOnly value={generated} className="w-full font-mono text-xs" onFocus={(e) => e.target.select()} aria-label="Signing secret" />
            <CopyButton text={generated} />
          </div>
          <p className="text-xs text-ink-3">The X-RuaLens-Signature header is an HMAC-SHA256 of the timestamp and the body.</p>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title={channel ? `Edit ${channel.name}` : 'Add channel'}
      description="Alerts and the weekly digest are sent to channels."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" form="channel-form" type="submit" loading={save.isPending} disabled={invalid}>
            {channel ? 'Save' : 'Add channel'}
          </Button>
        </>
      }
    >
      <form
        id="channel-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        {!channel && (
          <div className="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label="Kind of channel">
            {(['webhook', 'email'] as const).map((k) => {
              const Icon = k === 'email' ? Mail : Webhook
              const disabled = k === 'email' && !config.features.email
              return (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={kind === k}
                  disabled={disabled}
                  onClick={() => setKind(k)}
                  className={clsx(
                    'flex items-start gap-2 rounded-lg border p-3 text-left disabled:cursor-not-allowed disabled:opacity-50',
                    kind === k ? 'border-accent ring-1 ring-accent' : 'border-line hover:border-line-strong',
                  )}
                >
                  <Icon className="mt-0.5 size-4 shrink-0" aria-hidden />
                  <span>
                    <b className="block text-sm font-medium">{k === 'email' ? 'Email' : 'Webhook'}</b>
                    <small className="block text-xs text-ink-3">
                      {k === 'webhook'
                        ? 'A signed POST request for each alert.'
                        : disabled
                          ? 'Not configured on this instance.'
                          : 'Alerts and the weekly digest by email.'}
                    </small>
                  </span>
                </button>
              )
            })}
          </div>
        )}
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={kind === 'email' ? 'Ops team' : 'Incident webhook'} required maxLength={100} />
        </Field>
        {kind === 'email' ? (
          <>
            <Field label="Recipients" hint="Press Enter after each address, up to 20.">
              <RecipientsInput value={recipients} onChange={setRecipients} />
            </Field>
            <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
              <Switch checked={digest} onCheckedChange={setDigest} aria-label="Weekly digest" className="mt-0.5" />
              <div>
                <b className="block text-sm font-medium">Weekly digest</b>
                <p className="text-xs text-ink-3">A summary of the last week every Monday: pass rates, new senders and open alerts.</p>
              </div>
            </div>
          </>
        ) : (
          <>
            <Field label="URL" hint="RuaLens sends a signed POST request for each alert.">
              <Input type="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://hooks.example.com/rualens" required />
            </Field>
            <Field
              label="Signing secret"
              hint={
                channel
                  ? 'Leave empty to keep the current secret. A new one replaces it on save.'
                  : 'Leave empty to have RuaLens generate one, shown once after saving.'
              }
            >
              <div className="flex gap-2">
                <Input
                  value={secret}
                  onChange={(e) => setSecret(e.target.value)}
                  minLength={16}
                  maxLength={256}
                  autoComplete="off"
                  spellCheck={false}
                  className="w-full font-mono text-xs"
                  placeholder={channel?.has_secret ? 'Unchanged' : undefined}
                />
                <Button type="button" onClick={() => setSecret(randomSecret())}>
                  <KeyRound className="size-3.5" aria-hidden /> Generate
                </Button>
                {secret && <CopyButton text={secret} />}
              </div>
            </Field>
          </>
        )}
        {save.error && <ErrorBox error={save.error} />}
      </form>
    </Modal>
  )
}

export function AlertRules() {
  const { orgId, base, canAdmin } = useOrg()
  const channels = useChannels()
  const rules = useQuery({ queryKey: ['alert-rules', orgId], queryFn: () => api.get<AlertRule[]>(`${base}/alert-rules`) })
  // The rule being edited is in the link, so an alert can open its rule.
  const ruleParam = useDialogParam('rule')
  const editing = (canAdmin && rules.data?.find((r) => r.type === ruleParam.value)) || null

  return (
    <Card>
      <CardHeader title="Alert rules" description="Which alerts are raised, their thresholds and the channels they notify." />
      {rules.isPending || channels.isPending ? (
        <Spinner />
      ) : rules.error || channels.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={rules.error ?? channels.error} />
        </div>
      ) : (
        <>
          <ul className="divide-y divide-line border-t border-line">
            {rules.data.map((r) => (
              <RuleRow key={r.type} rule={r} channels={channels.data} onEdit={() => ruleParam.open(r.type)} />
            ))}
          </ul>
          <RuleSheet
            key={editing ? `${editing.type}-${editing.updated_at}` : 'none'}
            rule={editing}
            channels={channels.data}
            onClose={ruleParam.close}
          />
        </>
      )}
    </Card>
  )
}

/** useSaveRule patches an alert rule and refreshes the list. */
function useSaveRule(type: string) {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (r: Partial<Pick<AlertRule, 'enabled' | 'params' | 'channel_ids'>>) => api.patch<AlertRule>(`${base}/alert-rules/${type}`, r),
    onSettled: () => qc.invalidateQueries({ queryKey: ['alert-rules', orgId] }),
  })
}

function RuleRow({ rule, channels, onEdit }: { rule: AlertRule; channels: NotificationChannel[]; onEdit: () => void }) {
  const { canAdmin } = useOrg()
  const toggle = useSaveRule(rule.type)
  const params = rule.params as Record<string, number>
  const notified = channels.filter((c) => rule.channel_ids.includes(c.id))
  const label = alertTypeLabel(rule.type)
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-3 px-5 py-4">
      <Switch
        checked={rule.enabled}
        disabled={!canAdmin || toggle.isPending}
        aria-label={label}
        className="mt-0.5"
        onCheckedChange={(enabled) =>
          toggle.mutate(
            { enabled },
            {
              onSuccess: () => toast.success(`${label} ${enabled ? 'enabled' : 'disabled'}`),
              onError: (e) => toast.error(e.message),
            },
          )
        }
      />
      <div className="min-w-0">
        <b className="block text-sm font-medium">{label}</b>
        <p className="text-xs text-ink-3">{alertDescription(rule.type)}</p>
        <div className="mt-2 flex flex-wrap gap-1.5">
          {(alertParams[rule.type] ?? []).map((f) => (
            <span key={f.key} className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
              {i18n.t(f.label)}: <span className="num">{params[f.key]}</span>
            </span>
          ))}
          {notified.length === 0 ? (
            <span className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-3">Alerts page only</span>
          ) : (
            notified.map((c) => {
              const Icon = c.kind === 'email' ? Mail : Webhook
              return (
                <span key={c.id} className="inline-flex items-center gap-1 rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                  <Icon className="size-3" aria-hidden /> {c.name}
                </span>
              )
            })
          )}
        </div>
      </div>
      {canAdmin && (
        <Button size="sm" onClick={onEdit}>
          <Pencil className="size-3.5" aria-hidden /> Edit
        </Button>
      )}
    </li>
  )
}

/** RuleSheet edits the thresholds and channels of an alert rule in a drawer. */
function RuleSheet({ rule, channels, onClose }: { rule: AlertRule | null; channels: NotificationChannel[]; onClose: () => void }) {
  const [params, setParams] = useState<Record<string, number>>((rule?.params ?? {}) as Record<string, number>)
  const [channelIds, setChannelIds] = useState(rule?.channel_ids ?? [])
  const save = useSaveRule(rule?.type ?? '')
  const fields = rule ? (alertParams[rule.type] ?? []) : []
  return (
    <Sheet open={!!rule} onOpenChange={(o) => !o && onClose()}>
      {rule && (
        <SheetContent>
          <SheetHeader title={alertTypeLabel(rule.type)} description={alertDescription(rule.type)} />
          <form
            id="rule-form"
            className="contents"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate(
                { params, channel_ids: channelIds },
                {
                  onSuccess: () => {
                    toast.success('Alert rule saved')
                    onClose()
                  },
                },
              )
            }}
          >
            <SheetBody className="space-y-5">
              {fields.length > 0 ? (
                <div className="space-y-3">
                  <h3 className="text-xs font-medium tracking-wide text-ink-3 uppercase">Thresholds</h3>
                  {fields.map((f) => (
                    <Field key={f.key} label={i18n.t(f.label)} hint={`Between ${f.min.toLocaleString()} and ${f.max.toLocaleString()}.`}>
                      <Input
                        type="number"
                        min={f.min}
                        max={f.max}
                        value={params[f.key] ?? ''}
                        required
                        onChange={(e) => setParams((p) => ({ ...p, [f.key]: Number(e.target.value) }))}
                        className="w-40"
                      />
                    </Field>
                  ))}
                </div>
              ) : (
                <p className="text-sm text-ink-3">This rule has no thresholds.</p>
              )}
              <div className="space-y-2">
                <h3 className="text-xs font-medium tracking-wide text-ink-3 uppercase">Notify</h3>
                {channels.length === 0 ? (
                  <p className="text-sm text-ink-3">No channels yet: alerts are only listed on the alerts page.</p>
                ) : (
                  channels.map((ch) => {
                    const Icon = ch.kind === 'email' ? Mail : Webhook
                    return (
                      <label key={ch.id} className="flex items-center gap-2.5 text-sm">
                        <Checkbox
                          checked={channelIds.includes(ch.id)}
                          onCheckedChange={(on) => setChannelIds((ids) => (on ? [...ids, ch.id] : ids.filter((x) => x !== ch.id)))}
                        />
                        <Icon className="size-4 text-ink-3" aria-hidden />
                        {ch.name}
                      </label>
                    )
                  })
                )}
              </div>
              {save.error && <ErrorBox error={save.error} />}
            </SheetBody>
            <SheetFooter>
              <Button type="button" variant="ghost" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={save.isPending}>
                Save
              </Button>
            </SheetFooter>
          </form>
        </SheetContent>
      )}
    </Sheet>
  )
}
