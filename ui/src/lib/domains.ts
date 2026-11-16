import type { Tone } from '../components/ui'
import { staleDays } from './attention'
import { meterTone, ratio } from './format'
import type { DNSCheck, DNSFinding, Domain, SPFAnalysis } from './types'

/** A domain's status in the list, from its reports and sources. */
export function domainStatus(d: Domain, now = Date.now()): { tone: Tone; label: string } {
  const recent = !!d.last_report_at && now - Date.parse(d.last_report_at) < staleDays * 86_400_000
  if (!recent) return d.sources.length ? { tone: 'warning', label: 'No recent reports' } : { tone: 'warning', label: 'No connected source' }
  if (d.messages_30d && meterTone(ratio(d.compliant_30d, d.messages_30d)) !== 'good') {
    return { tone: meterTone(ratio(d.compliant_30d, d.messages_30d)), label: 'Low pass rate' }
  }
  return { tone: 'good', label: 'Healthy' }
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
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** healthCells sums up a domain's DNS records, for the strip at the top of its page. */
export function healthCells(dns: DNSCheck, spf: SPFAnalysis | undefined, d: Domain, parent?: string): HealthCell[] {
  return [dmarcCell(dns, d, parent), spfCell(dns, spf), dkimCell(dns), mtaSTSCell(dns), bimiCell(dns)]
}

function dmarcCell(dns: DNSCheck, d: Domain, parent?: string): HealthCell {
  const base = { key: 'dmarc', title: 'DMARC' } as const
  const t = dns.dmarc.tags
  const rua = (t?.rua ?? '')
    .split(',')
    .map((r) => r.trim().replace(/^mailto:/i, '').replace(/!.*$/, ''))
    .filter(Boolean)
  if ((dns.dmarc.records.length === 0 || !t) && parent) {
    return { ...base, tone: 'neutral', label: 'Inherited', text: `No record of its own: the policy of ${parent} applies.` }
  }
  if (dns.dmarc.records.length === 0 || !t) return { ...base, tone: 'critical', label: 'Missing', text: 'No DMARC record: receivers apply no policy and send no reports.' }
  const errors = errorsIn(dns.dmarc.findings)
  if (errors.length) return { ...base, tone: 'critical', label: plural(errors.length, 'error', 'errors'), text: errors[0].message }
  if (!rua.length) return { ...base, tone: 'warning', label: 'No rua', text: `p=${t.p}, but no rua address: receivers send no reports.` }
  if (!d.sources.length) return { ...base, tone: 'warning', label: 'No source', text: `Reports go to ${rua.join(', ')}, which no source reads.` }
  if (t.p === 'none') return { ...base, tone: 'warning', label: 'Monitoring', text: 'p=none: failing mail is still delivered.' }
  return {
    ...base,
    tone: 'good',
    label: 'OK',
    text: `p=${t.p}, ${t.adkim === 's' || t.aspf === 's' ? 'strict' : 'relaxed'} alignment, reports to ${rua.join(', ')}`,
  }
}

function spfCell(dns: DNSCheck, spf?: SPFAnalysis): HealthCell {
  const base = { key: 'spf', title: 'SPF' } as const
  if (dns.spf.records.length === 0) return { ...base, tone: 'neutral', label: 'None', text: 'No SPF record.' }
  if (!spf) return { ...base, tone: 'neutral', label: '…', text: 'Counting DNS lookups…' }
  const count = `${spf.lookups}/${spf.lookup_limit}`
  if (spf.lookups > spf.lookup_limit) {
    return { ...base, tone: 'critical', label: count, text: 'Too many DNS lookups: receivers return permerror.' }
  }
  const errors = errorsIn([...dns.spf.findings, ...spf.findings])
  if (errors.length) return { ...base, tone: 'critical', label: plural(errors.length, 'error', 'errors'), text: errors[0].message }
  const all = dns.spf.records[0].match(/\s([-~?+]?)all\b/)
  const ending = all ? `ends with ${all[1] || '+'}all` : 'no all term'
  const tone: Tone = warningsIn([...dns.spf.findings, ...spf.findings]).length ? 'warning' : 'good'
  return {
    ...base,
    tone,
    label: count,
    text: `${plural(spf.lookups, 'DNS lookup', 'DNS lookups')}, ${plural(spf.void_lookups, 'void lookup', 'void lookups')}, ${ending}`,
  }
}

function dkimCell(dns: DNSCheck): HealthCell {
  const base = { key: 'dkim', title: 'DKIM' } as const
  const keys = dns.dkim
  if (keys.length === 0) return { ...base, tone: 'neutral', label: 'None', text: 'No selectors seen in reports.' }
  const missing = keys.filter((k) => k.records.length === 0 || k.revoked)
  if (missing.length === keys.length) return { ...base, tone: 'critical', label: 'Not found', text: 'No published key for the selectors seen.' }
  const errors = errorsIn(keys.flatMap((k) => k.findings))
  if (errors.length || missing.length) {
    return { ...base, tone: 'critical', label: 'Errors', text: errors[0]?.message ?? `No key for ${missing.map((k) => k.selector).join(', ')}.` }
  }
  const weak = keys.filter((k) => k.key_type === 'rsa' && !!k.key_bits && k.key_bits < 2048)
  const names = keys.map((k) => k.selector)
  const list = names.length <= 2 ? names.join(' and ') : `${names.slice(0, 2).join(', ')} and ${names.length - 2} more`
  if (weak.length) return { ...base, tone: 'warning', label: 'Weak key', text: `${weak.map((k) => k.selector).join(', ')} uses a ${weak[0].key_bits}-bit RSA key.` }
  return { ...base, tone: 'good', label: plural(keys.length, 'key', 'keys'), text: list }
}

function mtaSTSCell(dns: DNSCheck): HealthCell {
  const base = { key: 'mta-sts', title: 'MTA-STS' } as const
  const m = dns.mta_sts
  if (!m || m.records.length === 0) return { ...base, tone: 'neutral', label: 'Not set up', text: 'Inbound TLS is not enforced.' }
  const errors = errorsIn(m.findings)
  if (errors.length || !m.policy) return { ...base, tone: 'critical', label: 'Errors', text: errors[0]?.message ?? 'The policy cannot be fetched.' }
  if (m.policy.mode === 'enforce') return { ...base, tone: 'good', label: 'Enforced', text: `Senders must use TLS to ${plural(m.policy.mx.length, 'MX host', 'MX hosts')}.` }
  return { ...base, tone: 'warning', label: m.policy.mode === 'testing' ? 'Testing' : 'Off', text: `mode=${m.policy.mode}: TLS failures are reported, not blocked.` }
}

function bimiCell(dns: DNSCheck): HealthCell {
  const base = { key: 'bimi', title: 'BIMI' } as const
  const b = dns.bimi
  const p = dns.dmarc.tags?.p
  if (!b || b.records.length === 0) {
    return p === 'none'
      ? { ...base, tone: 'neutral', label: 'Not eligible', text: 'Needs p=quarantine or p=reject.' }
      : { ...base, tone: 'neutral', label: 'Not set up', text: 'No logo shown in supporting inboxes.' }
  }
  const errors = errorsIn(b.findings)
  if (errors.length) return { ...base, tone: 'critical', label: 'Errors', text: errors[0].message }
  return { ...base, tone: 'good', label: 'Published', text: b.certificate_url ? 'Logo with a mark certificate.' : 'Logo without a mark certificate.' }
}

/** What each DMARC tag means, for the DNS records tab. */
export const dmarcTagInfo: Record<string, string> = {
  v: 'Version; always DMARC1.',
  p: 'Policy for mail failing DMARC: none delivers it, quarantine sends it to spam, reject refuses it.',
  sp: 'Policy for subdomains; the p policy applies when absent.',
  np: 'Policy for subdomains that do not exist; sp or p applies when absent.',
  pct: 'Share of failing mail the policy applies to; the rest gets the next weaker policy.',
  adkim: 'DKIM alignment: r (relaxed) accepts subdomains, s (strict) needs the exact domain.',
  aspf: 'SPF alignment: r (relaxed) accepts subdomains, s (strict) needs the exact domain.',
  rua: 'Addresses receivers send daily aggregate reports to.',
  ruf: 'Addresses receivers send failure reports to; few receivers send them.',
  fo: 'When failure reports are sent: 0 when both DKIM and SPF fail, 1 when either fails, d or s for DKIM or SPF.',
  rf: 'Format of failure reports.',
  ri: 'Requested interval between aggregate reports, in seconds.',
  t: 'Testing flag (DMARCbis): y asks receivers to apply the next weaker policy.',
  psd: 'Public suffix domain flag (DMARCbis).',
}
