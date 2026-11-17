import type { Tone } from '../components/ui'
import i18n, { msg, type MessageKey } from './i18n'
import type { ApprovedSender, FailureClass, Sender, SenderIP } from './types'

const kindLabels: Record<Sender['kind'], MessageKey> = {
  provider: msg('senders.kind.provider'),
  domain: msg('senders.kind.domain'),
  network: msg('senders.kind.network'),
  ip: msg('senders.kind.ip'),
}

/** senderKindLabel names how a sender is grouped. */
export const senderKindLabel = (k: Sender['kind']) => i18n.t(kindLabels[k])

/** senderFailing returns the messages of a sender that failed DMARC. */
export const senderFailing = (s: Sender) => s.messages - s.compliant

/** senderConcerning returns the failing messages of a sender that need attention: all but forwarded mail. */
export const senderConcerning = (s: Sender) => senderFailing(s) - s.failures.forwarding

/** A sender's one status: passing, or the main cause of its failing mail. */
export type SenderState = 'passing' | FailureClass

/**
 * senderState picks the status of a sender. Any failing mail besides forwarding sets it, by its main
 * class, so the status agrees with "Needs review"; forwarding alone shows as such.
 */
export function senderState(s: Sender): SenderState {
  const order: FailureClass[] = ['spoofing', 'misconfiguration', 'unknown']
  if (senderConcerning(s) > 0) {
    let top: FailureClass = 'unknown'
    for (const c of order) if (s.failures[c] > s.failures[top]) top = c
    return top
  }
  return s.failures.forwarding > 0 ? 'forwarding' : 'passing'
}

const stateLabels: Record<SenderState, MessageKey> = {
  passing: msg('senders.state.passing'),
  forwarding: msg('senders.state.forwarding'),
  misconfiguration: msg('senders.state.misconfiguration'),
  unknown: msg('senders.state.unknown'),
  spoofing: msg('senders.state.spoofing'),
}

/** senderStateLabel names a sender's status. */
export const senderStateLabel = (s: SenderState) => i18n.t(stateLabels[s])

export const senderStateTone: Record<SenderState, Tone> = {
  passing: 'good',
  forwarding: 'info',
  misconfiguration: 'warning',
  unknown: 'warning',
  spoofing: 'critical',
}

/** The segments of the senders list. Every sender is in exactly one besides All. */
export type SenderSegment = 'all' | 'review' | 'passing' | 'approved'

export function senderSegment(s: Sender): Exclude<SenderSegment, 'all'> {
  if (s.is_approved) return 'approved'
  return senderConcerning(s) > 0 ? 'review' : 'passing'
}

/** What an admin can approve for a sender: its provider, its reverse DNS group, or one of its IPs. */
export type ApproveTarget =
  | { kind: 'provider'; provider: string; label: string }
  | { kind: 'ptr_domain'; ptr_domain: string; label: string }
  | { kind: 'ip_range'; ip_range: string; label: string }

/** approveTargets lists what can be approved for a sender, the broadest first. */
export function approveTargets(s: Sender): ApproveTarget[] {
  const out: ApproveTarget[] = []
  if (s.provider) out.push({ kind: 'provider', provider: s.provider, label: i18n.t('senders.approve.provider', { name: s.name }) })
  else if (s.kind === 'domain') out.push({ kind: 'ptr_domain', ptr_domain: s.key, label: i18n.t('senders.approve.domain', { domain: s.key }) })
  for (const ip of s.ips) out.push({ kind: 'ip_range', ip_range: ip.ip, label: ip.ip })
  return out
}

/** ipBits parses an IPv4 or IPv6 address into its value and width, or null. */
function ipBits(ip: string): [bigint, number] | null {
  if (ip.includes('.') && !ip.includes(':')) {
    const parts = ip.split('.').map(Number)
    if (parts.length !== 4 || parts.some((p) => !Number.isInteger(p) || p < 0 || p > 255)) return null
    return [parts.reduce((n, p) => (n << 8n) | BigInt(p), 0n), 32]
  }
  const [head, tail = ''] = ip.split('::')
  const h = head ? head.split(':') : []
  const t = ip.includes('::') && tail ? tail.split(':') : []
  const groups = ip.includes('::') ? [...h, ...Array<string>(8 - h.length - t.length).fill('0'), ...t] : h
  if (groups.length !== 8 || groups.some((g) => !/^[0-9a-f]{1,4}$/i.test(g))) return null
  return [groups.reduce((n, g) => (n << 16n) | BigInt(parseInt(g, 16)), 0n), 128]
}

/** rangeContains tells whether a CIDR range (or single address) contains an address. */
export function rangeContains(range: string, ip: string): boolean {
  const [net, bitsStr] = range.split('/')
  const a = ipBits(net)
  const b = ipBits(ip)
  if (!a || !b || a[1] !== b[1]) return false
  const bits = bitsStr === undefined ? a[1] : Number(bitsStr)
  const shift = BigInt(a[1] - bits)
  return a[0] >> shift === b[0] >> shift
}

/** approvalsFor returns the approvals that cover any of a sender's IPs, whatever their domain scope. */
export function approvalsFor(s: Sender, approvals: ApprovedSender[], ips: SenderIP[] = s.ips): ApprovedSender[] {
  return approvals.filter((a) => {
    if (a.provider) return a.provider === s.provider
    if (a.ptr_domain) {
      const d = a.ptr_domain
      return ips.some((ip) => {
        const ptr = ip.ptr.toLowerCase().replace(/\.$/, '')
        return ptr === d || ptr.endsWith('.' + d)
      })
    }
    return !!a.ip_range && ips.some((ip) => rangeContains(a.ip_range!, ip.ip))
  })
}
