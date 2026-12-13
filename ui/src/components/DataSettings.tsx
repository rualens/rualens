import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../lib/confirm'
import { api } from '../lib/api'
import { fmtDate, fmtList } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'
import { retentionLabel, retentionOptions, shortened, type RetentionKey } from '../lib/retention'
import type { PrivacyStatus, RetentionSettings, RetentionStatus } from '../lib/types'
import { Badge, Button, Card, CardHeader, ErrorBox, Select, Spinner } from './ui'
import { Switch } from './ui/switch'

const kinds: { key: RetentionKey; oldest: keyof RetentionStatus['oldest']; label: MessageKey; help: MessageKey }[] = [
  {
    key: 'aggregate_days',
    oldest: 'aggregate',
    label: msg('retention.kind.aggregate'),
    help: msg('retention.help.aggregate'),
  },
  { key: 'forensic_days', oldest: 'forensic', label: msg('retention.kind.forensic'), help: msg('retention.help.forensic') },
  {
    key: 'raw_days',
    oldest: 'raw',
    label: msg('retention.kind.raw'),
    help: msg('retention.help.raw'),
  },
  {
    key: 'stats_days',
    oldest: 'stats',
    label: msg('retention.kind.stats'),
    help: msg('retention.help.stats'),
  },
  { key: 'audit_days', oldest: 'audit', label: msg('settings.tabs.audit'), help: msg('retention.help.audit') },
]

/** DataSettings holds the retention and privacy settings; owners edit them, others see them. */
export function DataSettings() {
  return (
    <>
      <Retention />
      <Privacy />
    </>
  )
}

function Retention() {
  const { t } = useTranslation()
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const q = useQuery({
    queryKey: ['retention', orgId],
    queryFn: () => api.get<RetentionStatus>(`${base}/settings/retention`),
  })
  const [draft, setDraft] = useState<RetentionSettings | null>(null)
  const confirm = useConfirm()
  const save = useMutation({
    mutationFn: (s: RetentionSettings) => api.patch<RetentionStatus>(`${base}/settings/retention`, s),
    onSuccess: (st) => {
      qc.setQueryData(['retention', orgId], st)
      setDraft(null)
      toast.success(t('retention.saved'))
    },
  })
  return (
    <Card>
      <CardHeader
        title={t('retention.title')}
        description={t('retention.description')}
      />
      {!isOwner && <p className="px-5 pb-3 text-xs text-ink-3">{t('retention.ownerOnly')}</p>}
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <div className="p-4">
          <ErrorBox error={q.error} />
        </div>
      ) : (
        <form
          className="divide-y divide-line border-t border-line"
          onSubmit={(e) => {
            e.preventDefault()
            if (!draft) return
            const cut = shortened(q.data, draft).map((k) => t(kinds.find((x) => x.key === k)!.label))
            if (!cut.length) return save.mutate(draft)
            confirm({
              title: t('confirm.title.shortenRetention'),
              message: t('retention.confirm', { kinds: fmtList(cut) }),
              confirmLabel: t('confirm.continue'),
              action: () => save.mutateAsync(draft),
            })
          }}
        >
          {kinds.map((k) => {
            const value = (draft ?? q.data)[k.key]
            const oldest = q.data.oldest[k.oldest]
            return (
              <div key={k.key} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
                <div className="min-w-0 flex-1 basis-64">
                  <div className="text-sm font-medium">{t(k.label)}</div>
                  <div className="text-xs text-ink-3">
                    {t(k.help)} {oldest ? t('retention.oldest', { date: fmtDate(oldest) }) : t('retention.noneStored')}
                  </div>
                </div>
                {isOwner ? (
                  <Select
                    aria-label={t('retention.of', { kind: t(k.label) })}
                    value={value ?? ''}
                    onChange={(e) =>
                      setDraft({ ...(draft ?? q.data), [k.key]: e.target.value ? Number(e.target.value) : null })
                    }
                    className="w-40"
                  >
                    {retentionOptions(k.key, value).map((d) => (
                      <option key={d ?? 'forever'} value={d ?? ''}>
                        {retentionLabel(d)}
                      </option>
                    ))}
                  </Select>
                ) : (
                  <span className="text-sm text-ink-2">{retentionLabel(value)}</span>
                )}
              </div>
            )
          })}
          {isOwner && (
            <div className="flex flex-wrap items-center gap-3 px-5 py-3">
              <Button type="submit" loading={save.isPending} disabled={!draft}>
                {t('sourcesPage.save')}
              </Button>
              {draft && (
                <Button type="button" variant="ghost" onClick={() => setDraft(null)}>
                  {t('common.cancel')}
                </Button>
              )}
              {save.error && <ErrorBox error={save.error} />}
            </div>
          )}
        </form>
      )}
    </Card>
  )
}

function Privacy() {
  const { t } = useTranslation()
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const q = useQuery({
    queryKey: ['privacy', orgId],
    queryFn: () => api.get<PrivacyStatus>(`${base}/settings/privacy`),
    // Follow the redaction of stored reports while it runs.
    refetchInterval: (query) =>
      query.state.data?.forensic_redaction && query.state.data.unredacted_reports > 0 ? 5000 : false,
  })
  const save = useMutation({
    mutationFn: (on: boolean) => api.patch<PrivacyStatus>(`${base}/settings/privacy`, { forensic_redaction: on }),
    onSuccess: (st) => {
      qc.setQueryData(['privacy', orgId], st)
      void qc.invalidateQueries({ queryKey: ['forensic', orgId] })
      toast.success(st.forensic_redaction ? t('privacy.on') : t('privacy.off'))
    },
  })
  const confirm = useConfirm()
  const toggle = (on: boolean) =>
    confirm({
      title: on ? t('confirm.title.redactOn') : t('confirm.title.redactOff'),
      message: on ? t('privacy.confirmOn') : t('privacy.confirmOff'),
      confirmLabel: t('confirm.continue'),
      tone: on ? 'danger' : 'primary',
      action: () => save.mutateAsync(on),
    })
  return (
    <Card>
      <CardHeader title={t('privacy.title')} description={t('privacy.description')} />
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <div className="p-4">
          <ErrorBox error={q.error} />
        </div>
      ) : (
        <div className="space-y-3 px-5 pb-5">
          <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
            <Switch
              checked={q.data.forensic_redaction}
              disabled={!isOwner || save.isPending}
              onCheckedChange={toggle}
              aria-label={t('privacy.redact')}
              className="mt-0.5"
            />
            <span>
              <span className="block text-sm font-medium">{t('privacy.redact')}</span>
              <span className="block text-xs text-ink-3">{t('privacy.redactHelp')}</span>
            </span>
          </div>
          {q.data.forensic_redaction ? (
            q.data.unredacted_reports > 0 ? (
              <Badge tone="info">{t('privacy.redacting', { count: q.data.unredacted_reports })}</Badge>
            ) : (
              <p className="flex items-center gap-1.5 text-xs text-ink-2">
                <ShieldCheck className="size-4 text-good" aria-hidden />
                {t('privacy.allRedacted')}
              </p>
            )
          ) : (
            q.data.unredacted_reports > 0 && (
              <p className="text-xs text-ink-3">{t('privacy.unredacted', { count: q.data.unredacted_reports })}</p>
            )
          )}
          {save.error && <ErrorBox error={save.error} />}
        </div>
      )}
    </Card>
  )
}
