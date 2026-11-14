import type { Tone } from '../components/ui'
import { ratio } from './format'
import type { MTASTSCheck, Source, TLSPolicyType } from './types'

export const tlsPolicyLabels: Record<TLSPolicyType, string> = {
  sts: 'MTA-STS',
  tlsa: 'DANE',
  'no-policy-found': 'No policy',
}

/** Result types of RFC 8460, plus "unspecified" for failures reported without details. */
const resultLabels: Record<string, string> = {
  'starttls-not-supported': 'STARTTLS not supported',
  'certificate-host-mismatch': 'Certificate host mismatch',
  'certificate-expired': 'Certificate expired',
  'certificate-not-trusted': 'Certificate not trusted',
  'validation-failure': 'Validation failure',
  'tlsa-invalid': 'Invalid TLSA record',
  'dnssec-invalid': 'Invalid DNSSEC',
  'dane-required': 'DANE required',
  'sts-policy-fetch-error': 'MTA-STS policy fetch error',
  'sts-policy-invalid': 'Invalid MTA-STS policy',
  'sts-webpki-invalid': 'MTA-STS certificate invalid',
  unspecified: 'Unspecified',
}

export const tlsResultLabel = (r: string) => resultLabels[r] ?? r

/** tlsTone grades a success rate: any failure is worth a look, many are critical. */
export function tlsTone(successful: number, failed: number): Tone {
  if (failed === 0) return 'good'
  return ratio(failed, successful + failed) >= 0.05 ? 'critical' : 'warning'
}

/** mailboxAddresses returns the addresses of the sources that name theirs, and whether every source does. */
export function mailboxAddresses(sources: Source[]): { addresses: string[]; complete: boolean } {
  const addresses: string[] = []
  let complete = true
  for (const s of sources) {
    const a = s.kind === 'imap' ? s.config.username : s.kind === 'msgraph' ? (s.config.mailbox ?? '') : ''
    if (a.includes('@')) addresses.push(a.toLowerCase())
    else complete = false
  }
  return { addresses, complete }
}

/** rptMailtos returns the mailto: destinations of a TLS-RPT record, lower-cased and without parameters. */
export function rptMailtos(check: MTASTSCheck | null | undefined): string[] {
  return (check?.tls_rpt.rua ?? [])
    .filter((u) => u.toLowerCase().startsWith('mailto:'))
    .map((u) => decodeURIComponent(u.slice(7).split('?')[0]).toLowerCase())
}

/**
 * tlsSetupHint explains why TLS reports may not reach RuaLens: no TLS-RPT record, no mailto: destination, no
 * source, or reports sent to an address that is not a connected mailbox. It returns null when none applies or
 * when the sources do not all name their address.
 */
export function tlsSetupHint(domain: string, check: MTASTSCheck | null | undefined, sources: Source[]): string | null {
  const { addresses, complete } = mailboxAddresses(sources)
  const target = addresses[0] ?? 'a mailbox connected to RuaLens'
  if (!check || check.tls_rpt.records.length === 0) {
    return `Publish a TXT record at _smtp._tls.${domain} with "v=TLSRPTv1; rua=mailto:${target}" to receive TLS reports.`
  }
  const mailtos = rptMailtos(check)
  if (mailtos.length === 0) {
    return `RuaLens reads TLS reports by email: add a mailto: destination, such as mailto:${target}, to the TLS-RPT record.`
  }
  if (sources.length === 0) {
    return `TLS reports go to ${mailtos.join(', ')}. Connect that mailbox on the Sources page to import them.`
  }
  if (complete && !mailtos.some((m) => addresses.includes(m))) {
    return `TLS reports go to ${mailtos.join(', ')}, which is not a connected mailbox: add it as a source or point the record to ${target}.`
  }
  return null
}
