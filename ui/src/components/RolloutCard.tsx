import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { ArrowRight, Check, CheckCircle2 } from 'lucide-react'
import { Link } from 'react-router'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { blockerMessage } from '../lib/findings'
import { fmtDate, fmtNumber, fmtPercent } from '../lib/format'
import { useOrg } from '../lib/hooks'
import i18n from '../lib/i18n'
import type { RolloutStatus, RolloutStep } from '../lib/types'
import { SuggestedRecord } from './CopyButton'
import { ApplyStep } from './DNSFix'
import { Badge, Card, CardHeader, ErrorBox, Spinner } from './ui'

/** stepLabel names a rollout step; inline, it is the form used within a sentence. */
const stepLabel = (s: RolloutStep, inline = false) =>
  s.policy === 'none'
    ? i18n.t(inline ? 'rollout.step.monitorInline' : 'rollout.step.monitor')
    : s.policy === 'reject'
      ? i18n.t(inline ? 'rollout.step.rejectInline' : 'rollout.step.reject')
      : i18n.t(inline ? 'rollout.step.quarantineInline' : 'rollout.step.quarantine', { pct: s.pct })

const stepRecord = (s: RolloutStep) => `p=${s.policy}${s.pct < 100 ? `; pct=${s.pct}` : ''}`

/** Where a blocker can be acted on, for the blockers that point to senders or sources. */
function blockerLink(code: string, orgId: string, domainId: string): { to: string; label: string } | null {
  switch (code) {
    case 'approved_failing':
    case 'unapproved_failures':
    case 'no_approved_senders':
      return { to: `/o/${orgId}/senders?domain=${domainId}&days=30`, label: i18n.t('nav.senders') }
    case 'no_reports':
      return { to: `/o/${orgId}/sources`, label: i18n.t('nav.sources') }
  }
  return null
}

/**
 * RolloutCard walks a domain from p=none to p=reject: the steps, time at the current one, readiness for the next,
 * what blocks it, and the record to publish. liveRecords are the DMARC records just looked up, to tell when the
 * next record is already published but not yet picked up by the periodic check.
 */
export function RolloutCard({ domainId, liveRecords }: { domainId: string; liveRecords?: string[] }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const q = useQuery({
    queryKey: ['rollout', orgId, domainId],
    queryFn: () => api.get<RolloutStatus>(`${base}/domains/${domainId}/rollout`),
  })
  return (
    <Card>
      <CardHeader
        title={t('rollout.title')}
        description={t('rollout.description')}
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
  const { t } = useTranslation()
  if (st.done) return <Badge tone="good">{t('rollout.complete')}</Badge>
  if (st.ready) return <Badge tone="good">{t('rollout.ready')}</Badge>
  return <Badge tone="warning">{t('rollout.notReady')}</Badge>
}

function RolloutBody({ st, domainId, liveRecords }: { st: RolloutStatus; domainId: string; liveRecords?: string[] }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const published = !!st.next_record && liveRecords?.length === 1 && liveRecords[0] === st.next_record.value
  // The record the next step replaces: the only one published, as the rollout last saw it.
  const current = st.records.length === 1 ? st.records[0] : ''
  return (
    <div className="space-y-5 p-4">
      <ol className="grid sm:grid-cols-5" aria-label={t('rollout.steps')}>
        {st.steps.map((s, i) => {
          // The last step, once reached, is both done and current.
          const state = i < st.step || (i === st.step && st.done) ? 'done' : i === st.step ? 'current' : 'todo'
          const when =
            i < st.step
              ? t('rollout.when.done')
              : i === st.step
                ? st.since
                  ? t('rollout.when.currentSince', { date: fmtDate(st.since) })
                  : t('rollout.when.current')
                : i === st.step + 1
                  ? t('rollout.when.next')
                  : t('rollout.when.later')
          return (
            <li
              key={i}
              aria-current={i === st.step ? 'step' : undefined}
              className="relative flex min-w-0 gap-3 pb-5 last:pb-0 sm:flex-col sm:gap-2.5 sm:pr-3 sm:pb-0"
            >
              {i < st.steps.length - 1 && (
                <span
                  aria-hidden
                  className={clsx(
                    'absolute rounded-full max-sm:top-9.5 max-sm:bottom-1 max-sm:left-[15px] max-sm:w-0.5 sm:top-[15px] sm:right-2.5 sm:left-10.5 sm:h-0.5',
                    state === 'done' ? 'bg-good' : 'bg-line-strong',
                  )}
                />
              )}
              <span
                className={clsx(
                  'num grid size-8 shrink-0 place-items-center rounded-full border-[1.5px] text-[13px] font-medium',
                  state === 'done' && 'border-good bg-good text-white',
                  state === 'current' && 'border-accent bg-accent text-accent-ink ring-4 ring-surface-2',
                  state === 'todo' && 'border-line-strong bg-surface text-ink-3',
                )}
              >
                {state === 'done' ? <Check className="size-4 stroke-3" aria-label={t('rollout.when.done')} /> : i + 1}
              </span>
              <span className="flex min-w-0 flex-col gap-0.5">
                <span className={clsx('text-[11px] tracking-wide uppercase', i === st.step ? 'font-medium text-ink' : 'text-ink-3')}>
                  {when}
                </span>
                <span className={clsx('text-sm font-medium', state === 'todo' && 'text-ink-2')}>{stepLabel(s)}</span>
                <span className="font-mono text-[11.5px] [overflow-wrap:anywhere] text-ink-3">{stepRecord(s)}</span>
              </span>
            </li>
          )
        })}
      </ol>

      {st.step >= 0 && st.since && (
        <p className="text-sm text-ink-2">
          {st.done
            ? t('rollout.rejectingFor', { count: st.days_at_step, since: fmtDate(st.since) })
            : t('rollout.atStepFor', { step: stepLabel(st.steps[st.step], true), count: st.days_at_step, since: fmtDate(st.since) })}
        </p>
      )}

      {st.done ? (
        <p className="flex items-start gap-2 text-sm text-ink-2">
          <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
          {t('rollout.doneHelp')}
        </p>
      ) : (
        st.step >= 0 && (
          <dl className="grid gap-3 sm:grid-cols-3">
            <Metric label={t('rollout.messages')} value={fmtNumber(st.messages)} />
            <Metric
              label={t('rollout.approvedPassing')}
              value={st.approved_messages ? fmtPercent(st.approved_compliant, st.approved_messages) : '–'}
              hint={t('rollout.approvedPassingHint', { rate: fmtPercent(98, 100, 0) })}
            />
            <Metric
              label={t('rollout.legitFailures')}
              value={fmtNumber(st.legit_failures)}
              hint={t('rollout.legitFailuresHint', { rate: fmtPercent(1, 100, 0) })}
            />
          </dl>
        )
      )}

      {st.blockers.length > 0 && (
        <section className="space-y-2">
          <h3 className="text-sm font-semibold">{st.ready ? t('rollout.notes') : t('rollout.beforeNext')}</h3>
          <ul className="space-y-2">
            {st.blockers.map((b) => {
              const link = blockerLink(b.code, orgId, domainId)
              return (
                <li key={b.code} className="flex flex-wrap items-start gap-x-2 gap-y-1 text-sm">
                  <Badge tone="warning">{t('rollout.blocker')}</Badge>
                  <span className="min-w-0 flex-1 text-ink-2">{blockerMessage(b)}</span>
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
            {st.step < 0 ? t('rollout.recordToPublish') : t('rollout.nextStep', { step: stepLabel(st.next, true) })}
          </h3>
          {!st.ready && st.step >= 0 && (
            <p className="text-xs text-ink-3">{t('rollout.publishWhenResolved')}</p>
          )}
          <SuggestedRecord
            type={st.next_record.type}
            name={st.next_record.name}
            value={st.next_record.value}
            actions={!published && <ApplyStep name={st.next_record.name} old={current} value={st.next_record.value} blockers={st.ready ? 0 : st.blockers.length} />}
          />
          {published && (
            <p className="flex items-start gap-2 text-sm text-ink-2">
              <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
              {t('rollout.alreadyPublished')}
            </p>
          )}
        </section>
      )}
      {!st.next && st.next_record && (
        <SuggestedRecord
          type={st.next_record.type}
          name={st.next_record.name}
          value={st.next_record.value}
          actions={<ApplyStep name={st.next_record.name} old={current} value={st.next_record.value} blockers={0} />}
        />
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
