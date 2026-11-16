import type { Tone } from '../components/ui'
import { ratio } from './format'
import i18n, { msg, type MessageKey } from './i18n'
import type { MTASTSCheck, Source, TLSPolicyType } from './types'

const policyLabels: Record<TLSPolicyType, MessageKey> = {
  sts: msg('tls.policy.sts'),
  tlsa: msg('tls.policy.tlsa'),
  'no-policy-found': msg('tls.policy.none'),
}

/** tlsPolicyLabel names a policy type of a TLS report. */
export const tlsPolicyLabel = (p: string) => (p in policyLabels ? i18n.t(policyLabels[p as TLSPolicyType]) : p)

/** Result types of RFC 8460, plus "unspecified" for failures reported without details. */
const resultLabels: Record<string, MessageKey> = {
  'starttls-not-supported': msg('tls.result.starttlsNotSupported'),
  'certificate-host-mismatch': msg('tls.result.certificateHostMismatch'),
  'certificate-expired': msg('tls.result.certificateExpired'),
  'certificate-not-trusted': msg('tls.result.certificateNotTrusted'),
  'validation-failure': msg('tls.result.validationFailure'),
  'tlsa-invalid': msg('tls.result.tlsaInvalid'),
  'dnssec-invalid': msg('tls.result.dnssecInvalid'),
  'dane-required': msg('tls.result.daneRequired'),
  'sts-policy-fetch-error': msg('tls.result.stsPolicyFetchError'),
  'sts-policy-invalid': msg('tls.result.stsPolicyInvalid'),
  'sts-webpki-invalid': msg('tls.result.stsWebpkiInvalid'),
  unspecified: msg('tls.result.unspecified'),
}

export const tlsResultLabel = (r: string) => (r in resultLabels ? i18n.t(resultLabels[r]) : r)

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
  const target = addresses[0] ?? i18n.t('tls.hint.anyMailbox')
  if (!check || check.tls_rpt.records.length === 0) {
    return i18n.t('tls.hint.noRecord', { name: `_smtp._tls.${domain}`, record: `v=TLSRPTv1; rua=mailto:${target}` })
  }
  const mailtos = rptMailtos(check)
  if (mailtos.length === 0) {
    return i18n.t('tls.hint.noMailto', { target: `mailto:${target}` })
  }
  if (sources.length === 0) {
    return i18n.t('tls.hint.noSource', { addresses: mailtos.join(', ') })
  }
  if (complete && !mailtos.some((m) => addresses.includes(m))) {
    return i18n.t('tls.hint.notConnected', { addresses: mailtos.join(', '), target })
  }
  return null
}
