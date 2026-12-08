import type { Tone } from '../components/ui'
import { staleDays } from './attention'
import { findingMessage } from './findings'
import { meterTone, ratio } from './format'
import i18n, { localized, msg, type MessageKey } from './i18n'
import type { DNSCheck, DNSFinding, Domain, SPFAnalysis } from './types'

/** A domain's status in the list, from its reports and sources. */
export function domainStatus(d: Domain, now = Date.now()): { tone: Tone; label: string } {
  const recent = !!d.last_report_at && now - Date.parse(d.last_report_at) < staleDays * 86_400_000
  if (!recent) {
    return { tone: 'warning', label: i18n.t(d.sources.length ? 'domains.status.noRecentReports' : 'domains.status.noSource') }
  }
  if (d.messages_30d && meterTone(ratio(d.compliant_30d, d.messages_30d)) !== 'good') {
    return { tone: meterTone(ratio(d.compliant_30d, d.messages_30d)), label: i18n.t('domains.status.lowPassRate') }
  }
  return { tone: 'good', label: i18n.t('domains.status.healthy') }
}

/**
 * parentDomain returns the closest other domain of the organization that a domain is a subdomain of. Without a
 * DMARC record of its own, the parent's policy applies to it.
 */
export function parentDomain(d: Pick<Domain, 'name'>, all: Pick<Domain, 'name'>[]): string | undefined {
  return all
    .filter((x) => x.name !== d.name && d.name.endsWith('.' + x.name))
    .sort((a, b) => b.name.length - a.name.length)[0]?.name
}

/** dailyPassRates returns the pass rate of each of the last `days` days, null on days without mail. */
export function dailyPassRates(d: Domain, days = 30, now = new Date()): (number | null)[] {
  const byDay = new Map(d.daily.map((x) => [x.day, x]))
  const out: (number | null)[] = []
  for (let i = days - 1; i >= 0; i--) {
    const day = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - i)).toISOString().slice(0, 10)
    const x = byDay.get(day)
    out.push(x?.messages ? x.compliant / x.messages : null)
  }
  return out
}

/** One cell of the DNS health strip: a record type, its state and a one-line summary. */
export interface HealthCell {
  key: 'dmarc' | 'spf' | 'dkim' | 'mta-sts' | 'bimi'
  title: string
  tone: Tone
  label: string
  text: string
}

const errorsIn = (f: DNSFinding[]) => f.filter((x) => x.severity === 'error')
const warningsIn = (f: DNSFinding[]) => f.filter((x) => x.severity === 'warning')
const listFmt = localized((l) => new Intl.ListFormat(l, { type: 'conjunction' }))
const errorCount = (n: number) => i18n.t('health.errorCount', { count: n })

/** healthCells sums up a domain's DNS records, for the strip at the top of its page. */
export function healthCells(dns: DNSCheck, spf: SPFAnalysis | undefined, d: Domain, parent?: string): HealthCell[] {
  return [dmarcCell(dns, d, parent), spfCell(dns, spf), dkimCell(dns), mtaSTSCell(dns), bimiCell(dns)]
}

function dmarcCell(dns: DNSCheck, d: Domain, parent?: string): HealthCell {
  const base = { key: 'dmarc', title: 'DMARC' } as const // i18n-ignore
  const t = dns.dmarc.tags
  const rua = (t?.rua ?? '')
    .split(',')
    .map((r) => r.trim().replace(/^mailto:/i, '').replace(/!.*$/, ''))
    .filter(Boolean)
  if ((dns.dmarc.records.length === 0 || !t) && parent) {
    return { ...base, tone: 'neutral', label: i18n.t('health.inherited'), text: i18n.t('health.dmarc.inherited', { parent }) }
  }
  if (dns.dmarc.records.length === 0 || !t) {
    return { ...base, tone: 'critical', label: i18n.t('health.missing'), text: i18n.t('health.dmarc.missing') }
  }
  const errors = errorsIn(dns.dmarc.findings)
  if (errors.length) return { ...base, tone: 'critical', label: errorCount(errors.length), text: findingMessage(errors[0]) }
  if (!rua.length) return { ...base, tone: 'warning', label: i18n.t('health.dmarc.noRua'), text: i18n.t('health.dmarc.noRuaHelp', { p: t.p }) }
  if (!d.sources.length) {
    return { ...base, tone: 'warning', label: i18n.t('health.dmarc.noSource'), text: i18n.t('health.dmarc.noSourceHelp', { rua: rua.join(', ') }) }
  }
  if (t.p === 'none') return { ...base, tone: 'warning', label: i18n.t('health.dmarc.monitoring'), text: i18n.t('health.dmarc.monitoringHelp') }
  return {
    ...base,
    tone: 'good',
    label: i18n.t('health.ok'),
    text: i18n.t(t.adkim === 's' || t.aspf === 's' ? 'health.dmarc.okStrict' : 'health.dmarc.okRelaxed', { p: t.p, rua: rua.join(', ') }),
  }
}

function spfCell(dns: DNSCheck, spf?: SPFAnalysis): HealthCell {
  const base = { key: 'spf', title: 'SPF' } as const // i18n-ignore
  if (dns.spf.records.length === 0) return { ...base, tone: 'neutral', label: i18n.t('health.none'), text: i18n.t('health.spf.none') }
  if (!spf) return { ...base, tone: 'neutral', label: '…', text: i18n.t('health.spf.counting') }
  const count = `${spf.lookups}/${spf.lookup_limit}`
  if (spf.lookups > spf.lookup_limit) {
    return { ...base, tone: 'critical', label: count, text: i18n.t('health.spf.tooMany') }
  }
  const errors = errorsIn([...dns.spf.findings, ...spf.findings])
  if (errors.length) return { ...base, tone: 'critical', label: errorCount(errors.length), text: findingMessage(errors[0]) }
  const all = dns.spf.records[0].match(/\s([-~?+]?)all\b/)
  const tone: Tone = warningsIn([...dns.spf.findings, ...spf.findings]).length ? 'warning' : 'good'
  return {
    ...base,
    tone,
    label: count,
    text: i18n.t(all ? 'health.spf.summary' : 'health.spf.summaryNoAll', {
      lookups: spf.lookups,
      void: spf.void_lookups,
      all: `${all?.[1] || '+'}all`,
    }),
  }
}

function dkimCell(dns: DNSCheck): HealthCell {
  const base = { key: 'dkim', title: 'DKIM' } as const // i18n-ignore
  const keys = dns.dkim
  if (keys.length === 0) return { ...base, tone: 'neutral', label: i18n.t('health.none'), text: i18n.t('health.dkim.none') }
  const missing = keys.filter((k) => k.records.length === 0 || k.revoked)
  if (missing.length === keys.length) {
    return { ...base, tone: 'critical', label: i18n.t('health.dkim.notFound'), text: i18n.t('health.dkim.notFoundHelp') }
  }
  const errors = errorsIn(keys.flatMap((k) => k.findings))
  if (errors.length || missing.length) {
    return {
      ...base,
      tone: 'critical',
      label: i18n.t('health.errors'),
      text: errors[0] ? findingMessage(errors[0]) : i18n.t('health.dkim.noKey', { selectors: missing.map((k) => k.selector).join(', ') }),
    }
  }
  const weak = keys.filter((k) => k.key_type === 'rsa' && !!k.key_bits && k.key_bits < 2048)
  const names = keys.map((k) => k.selector)
  const list =
    names.length <= 2
      ? listFmt().format(names)
      : i18n.t('attention.andMore', { names: names.slice(0, 2).join(', '), count: names.length - 2 })
  if (weak.length) {
    return {
      ...base,
      tone: 'warning',
      label: i18n.t('health.dkim.weak'),
      text: i18n.t('health.dkim.weakHelp', { selectors: weak.map((k) => k.selector).join(', '), bits: weak[0].key_bits }),
    }
  }
  return { ...base, tone: 'good', label: i18n.t('health.dkim.keys', { count: keys.length }), text: list }
}

function mtaSTSCell(dns: DNSCheck): HealthCell {
  const base = { key: 'mta-sts', title: 'MTA-STS' } as const // i18n-ignore
  const m = dns.mta_sts
  if (!m || m.records.length === 0) return { ...base, tone: 'info', label: i18n.t('health.notSetUp'), text: i18n.t('health.mtasts.none') }
  const errors = errorsIn(m.findings)
  if (errors.length || !m.policy) {
    return { ...base, tone: 'critical', label: i18n.t('health.errors'), text: errors[0] ? findingMessage(errors[0]) : i18n.t('health.mtasts.unfetched') }
  }
  if (m.policy.mode === 'enforce') {
    return { ...base, tone: 'good', label: i18n.t('health.mtasts.enforced'), text: i18n.t('health.mtasts.enforcedHelp', { count: m.policy.mx.length }) }
  }
  return {
    ...base,
    tone: 'warning',
    label: i18n.t(m.policy.mode === 'testing' ? 'health.mtasts.testing' : 'health.mtasts.off'),
    text: i18n.t('health.mtasts.testingHelp', { mode: m.policy.mode }),
  }
}

function bimiCell(dns: DNSCheck): HealthCell {
  const base = { key: 'bimi', title: 'BIMI' } as const // i18n-ignore
  const b = dns.bimi
  const p = dns.dmarc.tags?.p
  if (!b || b.records.length === 0) {
    return p === 'none'
      ? { ...base, tone: 'neutral', label: i18n.t('health.bimi.notEligible'), text: i18n.t('health.bimi.notEligibleHelp') }
      : { ...base, tone: 'info', label: i18n.t('health.notSetUp'), text: i18n.t('health.bimi.none') }
  }
  const errors = errorsIn(b.findings)
  if (errors.length) return { ...base, tone: 'critical', label: i18n.t('health.errors'), text: findingMessage(errors[0]) }
  return {
    ...base,
    tone: 'good',
    label: i18n.t('health.bimi.published'),
    text: i18n.t(b.certificate_url ? 'health.bimi.withCertificate' : 'health.bimi.withoutCertificate'),
  }
}

/** What each DMARC tag means, for the DNS records tab. */
const dmarcTags: Record<string, MessageKey> = {
  v: msg('dmarcTags.v'),
  p: msg('dmarcTags.p'),
  sp: msg('dmarcTags.sp'),
  np: msg('dmarcTags.np'),
  pct: msg('dmarcTags.pct'),
  adkim: msg('dmarcTags.adkim'),
  aspf: msg('dmarcTags.aspf'),
  rua: msg('dmarcTags.rua'),
  ruf: msg('dmarcTags.ruf'),
  fo: msg('dmarcTags.fo'),
  rf: msg('dmarcTags.rf'),
  ri: msg('dmarcTags.ri'),
  t: msg('dmarcTags.t'),
  psd: msg('dmarcTags.psd'),
}

/** dmarcTagInfo says what a DMARC tag means, if it is a known one. */
export const dmarcTagInfo = (tag: string): string | undefined => (dmarcTags[tag] ? i18n.t(dmarcTags[tag]) : undefined)

/**
 * parseDomainList reads domain names from pasted text or a CSV file: the first field of each line, skipping blank
 * lines, comments and a header line whose first field is not a domain name.
 */
export function parseDomainList(text: string): string[] {
  const lines = text
    .split(/\r?\n/)
    .map((l) => l.split(/[,;\t]/)[0].trim().replace(/^"|"$/g, ''))
    .filter((l) => l && !l.startsWith('#'))
  if (lines.length > 0 && !lines[0].includes('.')) lines.shift()
  return lines
}
