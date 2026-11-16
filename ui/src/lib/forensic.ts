import type { Tone } from '../components/ui'
import type { ForensicVerdict } from './types'

/** How each verdict reads, its tone, and what it means. */
export const verdicts: Record<ForensicVerdict, { label: string; tone: Tone; help: string }> = {
  spoofing: {
    label: 'Spoofing',
    tone: 'critical',
    help: 'Sent from a server outside your approved senders and known providers, passing neither DKIM nor SPF.',
  },
  unverified: {
    label: 'Unverified',
    tone: 'warning',
    help: 'Sent from a server RuaLens does not know, which authenticated as another domain or could not be identified.',
  },
  forwarding: {
    label: 'Forwarding',
    tone: 'info',
    help: 'Relayed by a forwarding service or mailing list, which breaks SPF and often DKIM. The original sender may be legitimate.',
  },
  misconfigured: {
    label: 'Misconfigured',
    tone: 'warning',
    help: 'Sent by an approved sender or a known provider that does not authenticate as your domain. Set up DKIM or SPF for it.',
  },
}

/** Delivery results of RFC 6591: what the receiver did with the message. */
const deliveries: Record<string, { label: string; tone: Tone; help: string }> = {
  reject: { label: 'Rejected', tone: 'good', help: 'The receiver refused the message, so it was not delivered.' },
  policy: { label: 'Blocked by policy', tone: 'good', help: 'The receiver applied a policy and did not deliver the message.' },
  spam: { label: 'Sent to spam', tone: 'warning', help: 'The receiver delivered the message to the spam folder.' },
  delivered: { label: 'Delivered', tone: 'critical', help: 'The receiver delivered the message to the inbox despite the failure.' },
  other: { label: 'Other', tone: 'neutral', help: 'The receiver handled the message in another way.' },
}

export const delivery = (result: string) =>
  deliveries[result] ?? { label: result ? result : 'Not reported', tone: 'neutral' as Tone, help: 'The receiver did not say what it did with the message.' }

/** authFailureLabels names the mechanisms of the Auth-Failure field. */
const authFailureLabels: Record<string, string> = { dmarc: 'DMARC', dkim: 'DKIM', spf: 'SPF', adsp: 'ADSP', bodyhash: 'Body hash', revoked: 'Revoked key', signature: 'Signature' }
export const authFailureLabel = (s: string) => authFailureLabels[s] ?? s
