import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ArrowRight, Check, CheckCircle2 } from 'lucide-react'
import { Link } from 'react-router'

import { api } from '../lib/api'
import { fmtDate, fmtNumber, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { RolloutStatus, RolloutStep } from '../lib/types'
import { SuggestedRecord } from './CopyButton'
import { Badge, Card, CardHeader, ErrorBox, Spinner } from './ui'

const stepLabel = (s: RolloutStep) =>
  s.policy === 'none' ? 'Monitor' : s.policy === 'reject' ? 'Reject' : `Quarantine ${s.pct}%`

const stepRecord = (s: RolloutStep) => `p=${s.policy}${s.pct < 100 ? `; pct=${s.pct}` : ''}`

/** Where a blocker can be acted on, for the blockers that point to senders or sources. */
function blockerLink(code: string, orgId: string, domainId: string): { to: string; label: string } | null {
  switch (code) {
    case 'approved_failing':
    case 'unapproved_failures':
    case 'no_approved_senders':
      return { to: `/o/${orgId}/senders?domain=${domainId}&days=30`, label: 'Senders' }
    case 'no_reports':
      return { to: `/o/${orgId}/sources`, label: 'Sources' }
  }
  return null
}

/**
 * RolloutCard walks a domain from p=none to p=reject: the steps, time at the current one, readiness for the next,
 * what blocks it, and the record to publish. liveRecords are the DMARC records just looked up, to tell when the
 * next record is already published but not yet picked up by the periodic check.
 */
export function RolloutCard({ domainId, liveRecords }: { domainId: string; liveRecords?: string[] }) {
  const { orgId, base } = useOrg()
  const q = useQuery({
    queryKey: ['rollout', orgId, domainId],
    queryFn: () => api.get<RolloutStatus>(`${base}/domains/${domainId}/rollout`),
  })
  return (
    <Card>
      <CardHeader
        title="Policy rollout"
        description="Move from monitoring to rejecting spoofed mail in safe steps, with subdomains following"
        actions={q.data && <Status st={q.data} />}
      />
      {q.isPending ? (
        <Spinner />
      ) : q.error ? (
        <div className="p-4">
          <ErrorBox error={q.error} />
        </div>
      ) : (
        <RolloutBody st={q.data} domainId={domainId} liveRecords={liveRecords} />
      )}
    </Card>
  )
}

function Status({ st }: { st: RolloutStatus }) {
  if (st.done) return <Badge tone="good">Complete</Badge>
  if (st.ready) return <Badge tone="good">Ready for the next step</Badge>
  return <Badge tone="warning">Not ready yet</Badge>
}

function RolloutBody({ st, domainId, liveRecords }: { st: RolloutStatus; domainId: string; liveRecords?: string[] }) {
  const { orgId } = useOrg()
  const published = !!st.next_record && liveRecords?.length === 1 && liveRecords[0] === st.next_record.value
  return (
    <div className="space-y-5 p-4">
      <ol className="grid gap-2 sm:grid-cols-5" aria-label="Rollout steps">
        {st.steps.map((s, i) => {
          const state = i < st.step || (i === st.step && st.done) ? 'done' : i === st.step ? 'current' : 'todo'
          const when = state === 'done' ? 'Done' : state === 'current' ? 'Current' : i === st.step + 1 ? 'Next' : 'Later'
          return (
            <li
              key={i}
              aria-current={state === 'current' ? 'step' : undefined}
              className={clsx(
                'flex items-center gap-2.5 rounded-md border px-3 py-2 sm:flex-col sm:items-start sm:gap-1',
                state === 'current' ? 'border-accent bg-surface-2' : 'border-line',
              )}
            >
              <span
                className={clsx(
                  'grid size-6 shrink-0 place-items-center rounded-full text-xs font-semibold',
                  state === 'done' && 'bg-good text-white',
                  state === 'current' && 'bg-accent text-accent-ink',
                  state === 'todo' && 'border border-line text-ink-3',
                )}
              >
                {state === 'done' ? <Check className="size-3.5" aria-label="Done" /> : i + 1}
              </span>
              <span className="min-w-0">
                <span className={clsx('block text-sm', state === 'current' ? 'font-semibold' : 'text-ink-2')}>
                  {stepLabel(s)}
                </span>
                <span className="block font-mono text-[11px] text-ink-3">{stepRecord(s)}</span>
                <span className={clsx('mt-0.5 block text-[11px] font-medium', state === 'current' ? 'text-ink' : 'text-ink-3')}>{when}</span>
              </span>
            </li>
          )
        })}
      </ol>

      {st.step >= 0 && st.since && (
        <p className="text-sm text-ink-2">
          {st.done ? 'Rejecting failing mail' : `At ${stepLabel(st.steps[st.step]).toLowerCase()}`} for{' '}
          <span className="tabular font-medium text-ink">
            {st.days_at_step} {st.days_at_step === 1 ? 'day' : 'days'}
          </span>
          , since {fmtDate(st.since)}.
        </p>
      )}

      {st.done ? (
        <p className="flex items-start gap-2 text-sm text-ink-2">
          <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
          Receivers reject mail failing DMARC for this domain. Keep watching new senders and failures, so legitimate mail
          keeps passing.
        </p>
      ) : (
        st.step >= 0 && (
          <dl className="grid gap-3 sm:grid-cols-3">
            <Metric label="Messages, last 30 days" value={fmtNumber(st.messages)} />
            <Metric
              label="Approved senders passing"
              value={st.approved_messages ? fmtPercent(st.approved_compliant, st.approved_messages) : '–'}
              hint="at least 98%"
            />
            <Metric
              label="Unapproved, legitimate-looking failures"
              value={fmtNumber(st.legit_failures)}
              hint="at most 1% of messages"
            />
          </dl>
        )
      )}

      {st.blockers.length > 0 && (
        <section className="space-y-2">
          <h3 className="text-sm font-semibold">{st.ready ? 'Notes' : 'Before the next step'}</h3>
          <ul className="space-y-2">
            {st.blockers.map((b) => {
              const link = blockerLink(b.code, orgId, domainId)
              return (
                <li key={b.code} className="flex flex-wrap items-start gap-x-2 gap-y-1 text-sm">
                  <Badge tone="warning">blocker</Badge>
                  <span className="min-w-0 flex-1 text-ink-2">{b.message}</span>
                  {link && (
                    <Link
                      to={link.to}
                      className="inline-flex items-center gap-1 text-xs font-medium text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current"
                    >
                      {link.label} <ArrowRight className="size-3.5" aria-hidden />
                    </Link>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
      )}

      {st.next && st.next_record && (
        <section className="space-y-2">
          <h3 className="text-sm font-semibold">
            {st.step < 0 ? 'Record to publish' : `Next step: ${stepLabel(st.next).toLowerCase()}`}
          </h3>
          {!st.ready && st.step >= 0 && (
            <p className="text-xs text-ink-3">Publish it once the points above are resolved.</p>
          )}
          <SuggestedRecord type={st.next_record.type} name={st.next_record.name} value={st.next_record.value} />
          {published && (
            <p className="flex items-start gap-2 text-sm text-ink-2">
              <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
              DNS already shows this record. The rollout moves to the next step after the next periodic check.
            </p>
          )}
        </section>
      )}
      {!st.next && st.next_record && (
        <SuggestedRecord type={st.next_record.type} name={st.next_record.name} value={st.next_record.value} />
      )}
    </div>
  )
}

function Metric({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-md border border-line px-3 py-2">
      <dt className="text-xs text-ink-3">{label}</dt>
      <dd className="tabular mt-0.5 text-lg font-semibold">{value}</dd>
      {hint && <dd className="text-xs text-ink-3">{hint}</dd>}
    </div>
  )
}
