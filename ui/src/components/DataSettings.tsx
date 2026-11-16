import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { api } from '../lib/api'
import { fmtDate, fmtNumber } from '../lib/format'
import { useOrg } from '../lib/hooks'
import { retentionLabel, retentionOptions, shortened, type RetentionKey } from '../lib/retention'
import type { PrivacyStatus, RetentionSettings, RetentionStatus } from '../lib/types'
import { Badge, Button, Card, CardHeader, ErrorBox, Select, Spinner } from './ui'
import { Switch } from './ui/switch'

const kinds: { key: RetentionKey; oldest: keyof RetentionStatus['oldest']; label: string; help: string }[] = [
  {
    key: 'aggregate_days',
    oldest: 'aggregate',
    label: 'Aggregate reports',
    help: 'Reports and their records, shown in the report explorer and sender details.',
  },
  { key: 'forensic_days', oldest: 'forensic', label: 'Failure reports', help: 'Reports about single failing messages.' },
  {
    key: 'raw_days',
    oldest: 'raw',
    label: 'Original reports',
    help: 'The files as received, for download. The parsed reports stay.',
  },
  {
    key: 'stats_days',
    oldest: 'stats',
    label: 'Daily statistics',
    help: 'Behind the dashboard, charts and trends, which keep their history when reports are deleted.',
  },
  { key: 'audit_days', oldest: 'audit', label: 'Audit log', help: 'Who changed what in this organization.' },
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
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const q = useQuery({
    queryKey: ['retention', orgId],
    queryFn: () => api.get<RetentionStatus>(`${base}/settings/retention`),
  })
  const [draft, setDraft] = useState<RetentionSettings | null>(null)
  const save = useMutation({
    mutationFn: (s: RetentionSettings) => api.patch<RetentionStatus>(`${base}/settings/retention`, s),
    onSuccess: (st) => {
      qc.setQueryData(['retention', orgId], st)
      setDraft(null)
      toast.success('Retention saved')
    },
  })
  return (
    <Card>
      <CardHeader
        title="Data retention"
        description="How long RuaLens keeps each kind of data. Older data is deleted every day."
      />
      {!isOwner && <p className="px-5 pb-3 text-xs text-ink-3">Only owners can change how long data is kept.</p>}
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
            const cut = shortened(q.data, draft).map((k) => kinds.find((x) => x.key === k)!.label.toLowerCase())
            if (
              cut.length &&
              !confirm(`Older ${cut.join(', ')} will be deleted within minutes. This cannot be undone. Continue?`)
            )
              return
            save.mutate(draft)
          }}
        >
          {kinds.map((k) => {
            const value = (draft ?? q.data)[k.key]
            const oldest = q.data.oldest[k.oldest]
            return (
              <div key={k.key} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
                <div className="min-w-0 flex-1 basis-64">
                  <div className="text-sm font-medium">{k.label}</div>
                  <div className="text-xs text-ink-3">
                    {k.help} {oldest ? `Oldest: ${fmtDate(oldest)}.` : 'None stored.'}
                  </div>
                </div>
                {isOwner ? (
                  <Select
                    aria-label={`Retention of ${k.label.toLowerCase()}`}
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
                Save
              </Button>
              {draft && (
                <Button type="button" variant="ghost" onClick={() => setDraft(null)}>
                  Cancel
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
      toast.success(st.forensic_redaction ? 'Redaction turned on' : 'Redaction turned off')
    },
    onError: (e) => toast.error(e.message),
  })
  const toggle = (on: boolean) => {
    const message = on
      ? 'Failure reports already stored will be redacted too: their addresses masked, and their subjects and other headers removed. This cannot be undone. Continue?'
      : 'New failure reports will be stored as received, with the addresses, subjects and headers of the failing messages. Reports already redacted stay redacted. Continue?'
    if (confirm(message)) save.mutate(on)
  }
  return (
    <Card>
      <CardHeader title="Privacy" description="What failure reports keep about the messages they describe." />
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
              aria-label="Redact personal data in failure reports"
              className="mt-0.5"
            />
            <span>
              <span className="block text-sm font-medium">Redact personal data in failure reports</span>
              <span className="block text-xs text-ink-3">
                Failure reports describe real messages. When on, the part before the @ of every address is masked,
                and the subject, body and headers other than authentication and routing ones are not stored. The
                domains, IPs and authentication results needed to fix failures stay.
              </span>
            </span>
          </div>
          {q.data.forensic_redaction ? (
            q.data.unredacted_reports > 0 ? (
              <Badge tone="info">
                Redacting {fmtNumber(q.data.unredacted_reports)} stored{' '}
                {q.data.unredacted_reports === 1 ? 'report' : 'reports'}…
              </Badge>
            ) : (
              <p className="flex items-center gap-1.5 text-xs text-ink-2">
                <ShieldCheck className="size-4 text-good" aria-hidden />
                All stored failure reports are redacted.
              </p>
            )
          ) : (
            q.data.unredacted_reports > 0 && (
              <p className="text-xs text-ink-3">
                {fmtNumber(q.data.unredacted_reports)} stored failure{' '}
                {q.data.unredacted_reports === 1 ? 'report contains' : 'reports contain'} personal data.
              </p>
            )
          )}
          {save.error && <ErrorBox error={save.error} />}
        </div>
      )}
    </Card>
  )
}
