import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ImageOff, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '../lib/api'
import { fmtDate } from '../lib/format'
import { useOrg } from '../lib/hooks'
import i18n from '../lib/i18n'
import type { BIMICheck, DKIMKey, DKIMSelector, DNSFinding, MTASTSCheck } from '../lib/types'
import { CopyButton } from './CopyButton'
import { Findings } from './Findings'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Input, type Tone } from './ui'

/** CheckStatus sums up findings: the worst severity with its count, OK, or not set up when nothing is published. */
function CheckStatus({ findings, published }: { findings: DNSFinding[]; published: boolean }) {
  const { t } = useTranslation()
  const errors = findings.filter((f) => f.severity === 'error').length
  const warnings = findings.filter((f) => f.severity === 'warning').length
  if (errors) return <Badge tone="critical">{t('health.errorCount', { count: errors })}</Badge>
  if (warnings) return <Badge tone="warning">{t('dnsCards.warningCount', { count: warnings })}</Badge>
  if (!published) return <Badge tone="info">{t('health.notSetUp')}</Badge>
  return <Badge tone="good">{t('health.ok')}</Badge>
}

function Record({ name, records, type = 'TXT' }: { name: string; records: string[]; type?: string }) {
  const { t } = useTranslation()
  return (
    <div className="min-w-0">
      <p className="mb-1 text-xs break-all text-ink-3">
        {type} {name}
      </p>
      {records.length === 0 && <p className="text-sm text-ink-3">{t('domain.noRecord')}</p>}
      {records.map((r) => (
        <RecordValue key={r} value={r} />
      ))}
    </div>
  )
}

/** RecordValue shows a published DNS record in full, with a Copy button. */
export function RecordValue({ value }: { value: string }) {
  return (
    <div className="mb-2 flex items-center gap-2 rounded-md bg-surface-2 py-1.5 pr-1.5 pl-3">
      <pre className="min-w-0 flex-1 font-mono text-xs break-all whitespace-pre-wrap">{value}</pre>
      <CopyButton text={value} />
    </div>
  )
}

function Section({ title, status, children }: { title: string; status?: ReactNode; children: ReactNode }) {
  return (
    <section className="min-w-0 space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{title}</h3>
        {status}
      </div>
      {children}
    </section>
  )
}

function keyLabel(k: DKIMKey): string {
  if (k.records.length === 0) return i18n.t('dnsCards.noKey')
  if (k.revoked) return i18n.t('dnsCards.revoked')
  const type = k.key_type === 'ed25519' ? 'Ed25519' : (k.key_type?.toUpperCase() ?? i18n.t('dnsCards.unknownType'))
  return k.key_bits ? i18n.t('dnsCards.keyBits', { type, bits: k.key_bits }) : type
}

/** fmtAge is the time since a date, in days under two months, then in months. */
function fmtAge(since: string): string {
  const days = Math.max(0, Math.floor((Date.now() - Date.parse(since)) / 86_400_000))
  return days < 60 ? i18n.t('dnsCards.days', { count: days }) : i18n.t('dnsCards.months', { count: Math.floor(days / 30.44) })
}

/** DKIMCard lists the DKIM keys of a domain's selectors; admins add and remove selectors by hand. */
export function DKIMCard({ domainId, domain, keys }: { domainId: string; domain: string; keys: DKIMKey[] }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const [selector, setSelector] = useState('')
  const refresh = () => qc.invalidateQueries({ queryKey: ['dns', orgId, domainId] })
  const add = useMutation({
    mutationFn: (s: string) => api.post<DKIMSelector>(`${base}/domains/${domainId}/dkim-selectors`, { selector: s }),
    onSuccess: () => {
      setSelector('')
      return refresh()
    },
  })
  const remove = useMutation({
    mutationFn: (s: string) => api.delete(`${base}/domains/${domainId}/dkim-selectors/${encodeURIComponent(s)}`),
    onSuccess: refresh,
  })
  return (
    <Card>
      <CardHeader
        title={'DKIM'}
        description={t('dnsCards.dkimHelp')}
      />
      {keys.length === 0 ? (
        <EmptyState icon={<KeyRound className="size-8" />} title={t('dnsCards.noSelectors')}>
          {t(canAdmin ? 'dnsCards.noSelectorsAdmin' : 'dnsCards.noSelectorsHelp', { domain })}
        </EmptyState>
      ) : (
        <ul className="divide-y divide-line">
          {keys.map((k) => (
            <li key={k.selector} className="space-y-2 px-4 py-3">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-mono text-sm font-semibold break-all">{k.selector}</span>
                <span className="text-xs text-ink-3">{k.source === 'manual' ? t('dnsCards.manual') : t('dnsCards.seen')}</span>
                <span className="text-xs text-ink-2">{keyLabel(k)}</span>
                {k.testing && <Badge tone="warning">{t('dnsCards.testMode')}</Badge>}
                <span className="ml-auto flex items-center gap-2">
                  <CheckStatus findings={k.findings} published />
                  {canAdmin && k.source === 'manual' && (
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={t('dnsCards.removeSelector', { selector: k.selector })}
                      loading={remove.isPending && remove.variables === k.selector}
                      onClick={() => remove.mutate(k.selector)}
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  )}
                </span>
              </div>
              <div className="flex items-center gap-2">
                <p className="min-w-0 flex-1 truncate font-mono text-xs text-ink-3" title={k.records.join('\n')}>
                  TXT {k.selector}._domainkey.{domain}
                  {k.records[0] && ` · ${k.records[0]}`}
                </p>
                {k.records[0] && <CopyButton text={k.records[0]} />}
              </div>
              {(k.key_since || k.last_seen) && (
                <p className="text-xs text-ink-3">
                  {[
                    k.key_since &&
                      t(k.key_changed ? 'dnsCards.keySince' : 'dnsCards.keySinceTracked', { date: fmtDate(k.key_since), age: fmtAge(k.key_since) }),
                    k.first_seen && k.last_seen && t('dnsCards.seenRange', { from: fmtDate(k.first_seen), to: fmtDate(k.last_seen) }),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              )}
              <Findings findings={k.findings} />
            </li>
          ))}
        </ul>
      )}
      {(remove.error || add.error) && (
        <div className="px-4 pb-3">
          <ErrorBox error={remove.error ?? add.error} />
        </div>
      )}
      {canAdmin && (
        <form
          className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (selector.trim()) add.mutate(selector.trim())
          }}
        >
          <label htmlFor="dkim-selector" className="sr-only">
            {t('dnsCards.selector')}
          </label>
          <Input
            id="dkim-selector"
            value={selector}
            onChange={(e) => setSelector(e.target.value)}
            placeholder={t('dnsCards.selectorPlaceholder')}
            className="max-w-64 font-mono"
          />
          <Button type="submit" size="sm" loading={add.isPending} disabled={!selector.trim()}>
            <Plus className="size-4" /> {t('dnsCards.addSelector')}
          </Button>
        </form>
      )}
    </Card>
  )
}

const modeTone: Record<string, Tone> = { enforce: 'good', testing: 'warning', none: 'neutral' }

function fmtSeconds(s: number): string {
  if (s >= 86400) return i18n.t('dnsCards.days', { count: Math.round(s / 86400) })
  if (s >= 3600) return i18n.t('dnsCards.hours', { count: Math.round(s / 3600) })
  return i18n.t('dnsCards.seconds', { count: s })
}

/** MTASTSCard shows the MTA-STS record and policy and the TLS-RPT record. */
export function MTASTSCard({ domain, check: m }: { domain: string; check: MTASTSCheck }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader
        title={t('dnsCards.mtasts')}
        description={t('dnsCards.mtastsHelp')}
        actions={<CheckStatus findings={m.findings} published={m.records.length > 0} />}
      />
      <div className="space-y-5 p-4">
        <Section title={'MTA-STS'}>
          <Record name={`_mta-sts.${domain}`} records={m.records} />
          {m.policy && (
            <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-2 text-sm">
              <dt className="text-ink-3">{t('dnsCards.mode')}</dt>
              <dd>
                <Badge tone={modeTone[m.policy.mode] ?? 'critical'}>{m.policy.mode || t('dnsCards.missing')}</Badge>
              </dd>
              <dt className="text-ink-3">{t('dnsCards.maxAge')}</dt>
              <dd className="tabular">{m.policy.max_age ? fmtSeconds(m.policy.max_age) : '–'}</dd>
              <dt className="self-start text-ink-3">{t('tlsReport.mxHosts')}</dt>
              <dd className="min-w-0 font-mono text-xs break-all">
                {m.policy.mx.length ? m.policy.mx.map((mx) => <div key={mx}>{mx}</div>) : '–'}
              </dd>
            </dl>
          )}
          {m.policy_url && (
            <p className="text-xs break-all text-ink-3">
              {t('dnsCards.policy')}{' '}
              <a href={m.policy_url} target="_blank" rel="noreferrer noopener" className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
                {m.policy_url}
              </a>
            </p>
          )}
        </Section>
        <Section title={'TLS-RPT'}>
          <Record name={`_smtp._tls.${domain}`} records={m.tls_rpt.records} />
        </Section>
        <Findings findings={m.findings} />
      </div>
    </Card>
  )
}

/** BIMICard shows the BIMI record, a preview of the logo and the certificate. */
export function BIMICard({ domain, check: b }: { domain: string; check: BIMICheck }) {
  const { t } = useTranslation()
  const logo = b.logo ? `data:image/svg+xml;base64,${b.logo}` : null
  return (
    <Card>
      <CardHeader
        title={'BIMI'}
        description={t('dnsCards.bimiHelp')}
        actions={<CheckStatus findings={b.findings} published={b.records.length > 0} />}
      />
      <div className="space-y-5 p-4">
        <Record name={`default._bimi.${domain}`} records={b.records} />
        {b.logo_url && (
          <div className="flex items-start gap-4">
            {logo ? (
              <div className="flex shrink-0 items-end gap-3" aria-label={t('dnsCards.logoPreview')}>
                <img src={logo} alt={t('dnsCards.bimiLogo')} className="size-16 rounded-md border border-line bg-white object-contain" />
                <img src={logo} alt="" className="size-10 rounded-full border border-line bg-white object-contain" />
              </div>
            ) : (
              <div className="grid size-16 shrink-0 place-items-center rounded-md border border-line bg-surface-2 text-ink-3">
                <ImageOff className="size-6" aria-label={t('dnsCards.noPreview')} />
              </div>
            )}
            <dl className="min-w-0 space-y-1 text-xs">
              <dt className="text-ink-3">{t('dnsCards.logo')}</dt>
              <dd className="break-all">
                <a href={b.logo_url} target="_blank" rel="noreferrer noopener" className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
                  {b.logo_url}
                </a>
              </dd>
              {b.certificate_url && (
                <>
                  <dt className="pt-1 text-ink-3">{t('dnsCards.certificate')}</dt>
                  <dd className="break-all">
                    <a href={b.certificate_url} target="_blank" rel="noreferrer noopener" className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
                      {b.certificate_url}
                    </a>
                    {b.certificate_expires && (
                      <span className="block text-ink-3">{t('dnsCards.expires', { date: fmtDate(b.certificate_expires) })}</span>
                    )}
                  </dd>
                </>
              )}
            </dl>
          </div>
        )}
        <Findings findings={b.findings} />
      </div>
    </Card>
  )
}
