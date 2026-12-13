import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Bell, Info, KeyRound, Pencil, Plus, Send, Trash2, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../lib/confirm'
import { alertDescription, alertGroup, alertParams, alertTypeLabel, type AlertGroup } from '../lib/alerts'
import { channelKindHelp, channelKindLabel, channelKinds, chatUrlHelp, chatUrlPlaceholder, isChat } from '../lib/channels'
import { ChannelIcon } from './ChannelIcon'
import { api } from '../lib/api'
import { fmtNumber, fmtRelative } from '../lib/format'
import { useConfig, useOrg } from '../lib/hooks'
import { languages, msg, type MessageKey } from '../lib/i18n'
import { useDialogParam } from '../lib/navigation'
import type { AlertRule, ChannelTestResult, NotificationChannel, SavedNotificationChannel } from '../lib/types'
import { CopyButton } from './CopyButton'
import { Badge, Button, Card, CardHeader, DocsLink, EmptyState, ErrorBox, Field, Input, Modal, Select, Spinner, Table, Td, Th } from './ui'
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
  const { t } = useTranslation()
  const { canAdmin } = useOrg()
  const config = useConfig()
  const channels = useChannels()
  const [editing, setEditing] = useState<NotificationChannel | 'new' | null>(null)

  return (
    <Card>
      <CardHeader
        title={t('notif.channels')}
        description={
          <>
            {t('notif.channelsHelp')}{' '}
            <DocsLink path="/guide/alerts/#notifications">{t('notif.channelsDocs')}</DocsLink>
          </>
        }
        actions={
          canAdmin && (
            <Button size="sm" onClick={() => setEditing('new')}>
              <Plus className="size-4" /> {t('notif.add')}
            </Button>
          )
        }
      />
      {!config.features.email && (
        <Notice>
          {t('notif.emailOff')} <code>{'RUALENS_SMTP_HOST'}</code> {t('notif.emailOffSet')}
        </Notice>
      )}
      {channels.isPending ? (
        <Spinner />
      ) : channels.error ? (
        <div className="p-4">
          <ErrorBox error={channels.error} />
        </div>
      ) : channels.data.length === 0 ? (
        <EmptyState icon={<Bell className="size-8" />} title={t('notif.empty')}>
          {t('notif.emptyHelp')}
        </EmptyState>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{t('notif.channel')}</Th>
              <Th>{t('notif.lastDelivery')}</Th>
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
  const { t } = useTranslation()
  if (ch.last_delivery_status === 'none') return <span className="text-xs text-ink-3">{t('notif.never')}</span>
  return (
    <>
      <Badge tone={ch.last_delivery_status === 'ok' ? 'good' : 'critical'}>
        {ch.last_delivery_status === 'ok' ? t('notif.delivered') : t('notif.failed')}
      </Badge>
      <div className="mt-1 text-xs text-ink-3">{fmtRelative(ch.last_delivery_at)}</div>
      {ch.last_delivery_status === 'error' && ch.last_delivery_error && (
        <div className="mt-1 max-w-72 text-xs break-words text-critical-ink">{ch.last_delivery_error}</div>
      )}
    </>
  )
}

function ChannelRow({ channel: ch, onEdit }: { channel: NotificationChannel; onEdit: () => void }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const confirm = useConfirm()
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/notification-channels/${ch.id}`),
    onSuccess: () => {
      toast.success(t('sourcesPage.deleted', { name: ch.name }))
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
    },
  })
  const test = useMutation({
    mutationFn: () => api.post<ChannelTestResult>(`${base}/notification-channels/${ch.id}/test`),
    onSuccess: (r) =>
      r.ok ? toast.success(t('notif.testSent', { name: ch.name })) : toast.error(t('notif.testFailed', { name: ch.name, error: r.error })),
    onError: (e) => toast.error(e.message),
  })
  return (
    <tr className="align-top">
      <Td>
        <div className="flex items-center gap-2 font-medium">
          <ChannelIcon kind={ch.kind} className="size-4 shrink-0 text-ink-3" label />
          {ch.name}
        </div>
        <div className="mt-0.5 text-xs text-ink-3">
          {ch.kind === 'email' ? (
            <>
              <div className="max-w-80 [overflow-wrap:anywhere]">{ch.config.recipients.join(', ')}</div>
              {ch.config.digest && <div>{t('notif.receivesDigest')}</div>}
            </>
          ) : ch.kind === 'webhook' ? (
            <div className="max-w-80 font-mono [overflow-wrap:anywhere]">{ch.config.url}</div>
          ) : (
            <div>{channelKindLabel(ch.kind)}</div>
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
              <Send className="size-3.5" aria-hidden /> {t('notif.sendTest')}
            </Button>
            <Button size="sm" variant="ghost" className="ml-1" onClick={onEdit} aria-label={t('sourcesPage.editName', { name: ch.name })}>
              <Pencil className="size-4" aria-hidden />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              aria-label={t('notif.deleteName', { name: ch.name })}
              loading={remove.isPending}
              onClick={() =>
                confirm({
                  title: t('confirm.title.deleteChannel'),
                  message: t('notif.deleteConfirm', { name: ch.name }),
                  confirmLabel: t('confirm.delete'),
                  action: () => remove.mutateAsync(),
                })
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
  const { t } = useTranslation()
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
          title={emailPattern.test(r) ? undefined : t('notif.invalidEmail')}
        >
          <span className="truncate">{r}</span>
          <button
            type="button"
            className="grid size-5 place-items-center rounded-full text-ink-3 hover:text-ink"
            aria-label={t('sourcesPage.removeDomain', { domain: r })}
            onClick={() => onChange(value.filter((x) => x !== r))}
          >
            <X className="size-3.5" aria-hidden />
          </button>
        </span>
      ))}
      <input
        aria-label={t('notif.addRecipient')}
        className="h-7 min-w-40 flex-1 bg-transparent px-1.5 text-sm outline-none"
        placeholder={value.length ? t('notif.addAnother') : 'dmarc@example.com'}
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
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const config = useConfig()
  const qc = useQueryClient()
  const [name, setName] = useState(channel?.name ?? '')
  const [kind, setKind] = useState<NotificationChannel['kind']>(channel?.kind ?? (config.features.email ? 'email' : 'webhook'))
  const [recipients, setRecipients] = useState<string[]>(channel?.kind === 'email' ? channel.config.recipients : [])
  const [digest, setDigest] = useState(channel?.kind === 'email' ? !!channel.config.digest : true)
  const [language, setLanguage] = useState(channel && channel.kind !== 'webhook' ? (channel.config.language ?? '') : '')
  const [url, setUrl] = useState(channel?.kind === 'webhook' ? channel.config.url : '')
  // The incoming webhook URL of a chat channel, never shown again once saved.
  const [chatUrl, setChatUrl] = useState('')
  const [secret, setSecret] = useState('')
  // A secret generated by the server is shown once, after saving.
  const [generated, setGenerated] = useState('')
  const invalid = kind === 'email' && (recipients.length === 0 || recipients.some((r) => !emailPattern.test(r)))

  const languageField = (
    <Field label={t('notif.language')} hint={kind === 'email' ? t('notif.languageHelp') : t('notif.languageChatHelp')}>
      <Select value={language} onChange={(e) => setLanguage(e.target.value)} className="w-full sm:w-64">
        <option value="">{t('notif.languageDefault')}</option>
        {languages.map((l) => (
          <option key={l.code} value={l.code}>
            {l.name}
          </option>
        ))}
      </Select>
    </Field>
  )

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name,
        config:
          kind === 'email'
            ? { recipients, digest, ...(language ? { language } : {}) }
            : kind === 'webhook'
              ? { url }
              : language
                ? { language }
                : {},
        ...(kind === 'webhook' && secret ? { secret: { signing_secret: secret } } : {}),
        ...(isChat(kind) && chatUrl ? { secret: { url: chatUrl.trim() } } : {}),
      }
      return channel
        ? api.patch<SavedNotificationChannel>(`${base}/notification-channels/${channel.id}`, body)
        : api.post<SavedNotificationChannel>(`${base}/notification-channels`, { ...body, kind })
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['channels', orgId] })
      void qc.invalidateQueries({ queryKey: ['alert-rules', orgId] })
      toast.success(channel ? t('notif.saved') : t('notif.added'))
      if (saved.signing_secret) setGenerated(saved.signing_secret)
      else onClose()
    },
  })

  if (generated) {
    return (
      <Modal
        open
        onClose={onClose}
        title={t('notif.secret')}
        footer={
          <Button variant="primary" onClick={onClose}>
            {t('notif.done')}
          </Button>
        }
      >
        <div className="space-y-3 text-sm">
          <p>{t('notif.secretShown')}</p>
          <div className="flex items-center gap-2">
            <Input readOnly value={generated} className="w-full font-mono text-xs" onFocus={(e) => e.target.select()} aria-label={t('notif.secret')} />
            <CopyButton text={generated} />
          </div>
          <p className="text-xs text-ink-3">{t('notif.signatureHelp')}</p>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title={channel ? t('sourcesPage.editName', { name: channel.name }) : t('notif.add')}
      description={t('notif.formHelp')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" form="channel-form" type="submit" loading={save.isPending} disabled={invalid}>
            {channel ? t('sourcesPage.save') : t('notif.add')}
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
          <div className="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label={t('notif.kind')}>
            {channelKinds.map((k) => {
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
                  <ChannelIcon kind={k} className="mt-0.5 size-4 shrink-0" />
                  <span>
                    <b className="block text-sm font-medium">{channelKindLabel(k)}</b>
                    <small className="block text-xs text-ink-3">{disabled ? t('notif.notConfigured') : channelKindHelp(k)}</small>
                  </span>
                </button>
              )
            })}
          </div>
        )}
        <Field label={t('domains.name')}>
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={kind === 'email' ? t('notif.emailPlaceholder') : kind === 'webhook' ? t('notif.webhookPlaceholder') : t('notif.chatPlaceholder')}
            required
            maxLength={100}
          />
        </Field>
        {kind === 'email' ? (
          <>
            <Field label={t('notif.recipients')} hint={t('notif.recipientsHelp')}>
              <RecipientsInput value={recipients} onChange={setRecipients} />
            </Field>
            <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
              <Switch checked={digest} onCheckedChange={setDigest} aria-label={t('notif.digest')} className="mt-0.5" />
              <div>
                <b className="block text-sm font-medium">{t('notif.digest')}</b>
                <p className="text-xs text-ink-3">{t('notif.digestHelp')}</p>
              </div>
            </div>
            {languageField}
          </>
        ) : isChat(kind) ? (
          <>
            <Field label={t('notif.chatUrl')} hint={chatUrlHelp(kind)}>
              <Input
                type="url"
                value={chatUrl}
                onChange={(e) => setChatUrl(e.target.value)}
                placeholder={channel?.has_secret ? t('sourcesPage.unchanged') : chatUrlPlaceholder[kind]}
                required={!channel}
                autoComplete="off"
                spellCheck={false}
                className="font-mono text-xs"
              />
            </Field>
            {languageField}
          </>
        ) : (
          <>
            <Field
              label={'URL'}
              hint={
                <>
                  {t('notif.urlHelp')} <DocsLink path="/api/webhooks/">{t('notif.webhookDocs')}</DocsLink>
                </>
              }
            >
              <Input
                type="url"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder={'https://hooks.example.com/rualens'}
                required
              />
            </Field>
            <Field
              label={t('notif.secret')}
              hint={channel ? t('notif.secretKeep') : t('notif.secretGenerate')}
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
                  placeholder={channel?.has_secret ? t('sourcesPage.unchanged') : undefined}
                />
                <Button type="button" onClick={() => setSecret(randomSecret())}>
                  <KeyRound className="size-3.5" aria-hidden /> {t('notif.generate')}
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

/** The sections of the rules page, in order. */
const ruleGroups: { group: AlertGroup; title: MessageKey; description: MessageKey }[] = [
  { group: 'data', title: msg('notif.ruleGroup.data'), description: msg('notif.ruleGroup.dataHelp') },
  { group: 'system', title: msg('notif.ruleGroup.system'), description: msg('notif.ruleGroup.systemHelp') },
]

export function AlertRules() {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const channels = useChannels()
  const rules = useQuery({ queryKey: ['alert-rules', orgId], queryFn: () => api.get<AlertRule[]>(`${base}/alert-rules`) })
  // The rule being edited is in the link, so an alert can open its rule.
  const ruleParam = useDialogParam('rule')
  const editing = (canAdmin && rules.data?.find((r) => r.type === ruleParam.value)) || null

  return (
    <Card>
      <CardHeader title={t('alertsPage.rules')} description={t('notif.rulesHelp')} />
      {rules.isPending || channels.isPending ? (
        <Spinner />
      ) : rules.error || channels.error ? (
        <div className="px-5 pb-5">
          <ErrorBox error={rules.error ?? channels.error} />
        </div>
      ) : (
        <>
          {ruleGroups.map((g) => {
            const groupRules = rules.data.filter((r) => alertGroup(r.type) === g.group)
            if (groupRules.length === 0) return null
            return (
              <section key={g.group} aria-labelledby={`rules-${g.group}`} className="border-t border-line">
                <div className="bg-surface-2 px-5 py-3">
                  <h3 id={`rules-${g.group}`} className="text-sm font-semibold">
                    {t(g.title)}
                  </h3>
                  <p className="text-xs text-ink-3">{t(g.description)}</p>
                </div>
                <ul className="divide-y divide-line border-t border-line">
                  {groupRules.map((r) => (
                    <RuleRow key={r.type} rule={r} channels={channels.data} onEdit={() => ruleParam.open(r.type)} />
                  ))}
                </ul>
              </section>
            )
          })}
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
  const { t } = useTranslation()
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
              onSuccess: () => toast.success(enabled ? t('notif.ruleOn', { rule: label }) : t('notif.ruleOff', { rule: label })),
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
              {t(f.label)}: <span className="num">{fmtNumber(params[f.key])}</span>
            </span>
          ))}
          {notified.length === 0 ? (
            <span className="rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-3">{t('notif.pageOnly')}</span>
          ) : (
            notified.map((c) => {
              return (
                <span key={c.id} className="inline-flex items-center gap-1 rounded bg-surface-2 px-1.5 py-0.5 text-xs text-ink-2">
                  <ChannelIcon kind={c.kind} className="size-3" /> {c.name}
                </span>
              )
            })
          )}
        </div>
      </div>
      {canAdmin && (
        <Button size="sm" onClick={onEdit}>
          <Pencil className="size-3.5" aria-hidden /> {t('sourcesPage.edit')}
        </Button>
      )}
    </li>
  )
}

/** RuleSheet edits the thresholds and channels of an alert rule in a drawer. */
function RuleSheet({ rule, channels, onClose }: { rule: AlertRule | null; channels: NotificationChannel[]; onClose: () => void }) {
  const { t } = useTranslation()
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
                    toast.success(t('notif.ruleSaved'))
                    onClose()
                  },
                },
              )
            }}
          >
            <SheetBody className="space-y-5">
              {fields.length > 0 ? (
                <div className="space-y-3">
                  <h3 className="text-xs font-medium tracking-wide text-ink-3 uppercase">{t('notif.thresholds')}</h3>
                  {fields.map((f) => (
                    <Field key={f.key} label={t(f.label)} hint={t('notif.between', { min: f.min, max: f.max })}>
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
                <p className="text-sm text-ink-3">{t('notif.noThresholds')}</p>
              )}
              <div className="space-y-2">
                <h3 className="text-xs font-medium tracking-wide text-ink-3 uppercase">{t('notif.notify')}</h3>
                {channels.length === 0 ? (
                  <p className="text-sm text-ink-3">{t('notif.noChannels')}</p>
                ) : (
                  channels.map((ch) => {
                    return (
                      <label key={ch.id} className="flex items-center gap-2.5 text-sm">
                        <Checkbox
                          checked={channelIds.includes(ch.id)}
                          onCheckedChange={(on) => setChannelIds((ids) => (on ? [...ids, ch.id] : ids.filter((x) => x !== ch.id)))}
                        />
                        <ChannelIcon kind={ch.kind} className="size-4 text-ink-3" />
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
                {t('common.cancel')}
              </Button>
              <Button type="submit" variant="primary" loading={save.isPending}>
                {t('sourcesPage.save')}
              </Button>
            </SheetFooter>
          </form>
        </SheetContent>
      )}
    </Sheet>
  )
}
