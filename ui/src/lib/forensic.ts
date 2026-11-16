import type { Tone } from '../components/ui'
import i18n, { msg, type MessageKey } from './i18n'
import type { ForensicVerdict } from './types'

interface Meaning {
  label: MessageKey
  tone: Tone
  help: MessageKey
}

const verdicts: Record<ForensicVerdict, Meaning> = {
  spoofing: { label: msg('forensic.verdict.spoofing'), tone: 'critical', help: msg('forensic.verdict.spoofingHelp') },
  unverified: { label: msg('forensic.verdict.unverified'), tone: 'warning', help: msg('forensic.verdict.unverifiedHelp') },
  forwarding: { label: msg('forensic.verdict.forwarding'), tone: 'info', help: msg('forensic.verdict.forwardingHelp') },
  misconfigured: { label: msg('forensic.verdict.misconfigured'), tone: 'warning', help: msg('forensic.verdict.misconfiguredHelp') },
}

const translate = (m: Meaning) => ({ label: i18n.t(m.label), tone: m.tone, help: i18n.t(m.help) })

/** verdict says how a verdict reads, its tone, and what it means. */
export const verdict = (v: ForensicVerdict) => translate(verdicts[v] ?? verdicts.unverified)

/** Delivery results of RFC 6591: what the receiver did with the message. */
const deliveries: Record<string, Meaning> = {
  reject: { label: msg('forensic.delivery.reject'), tone: 'good', help: msg('forensic.delivery.rejectHelp') },
  policy: { label: msg('forensic.delivery.policy'), tone: 'good', help: msg('forensic.delivery.policyHelp') },
  spam: { label: msg('forensic.delivery.spam'), tone: 'warning', help: msg('forensic.delivery.spamHelp') },
  delivered: { label: msg('forensic.delivery.delivered'), tone: 'critical', help: msg('forensic.delivery.deliveredHelp') },
  other: { label: msg('forensic.delivery.other'), tone: 'neutral', help: msg('forensic.delivery.otherHelp') },
}

/** delivery says what the receiver did with the message, as reported. */
export function delivery(result: string) {
  if (result in deliveries) return translate(deliveries[result])
  return {
    label: result || i18n.t('forensic.delivery.notReported'),
    tone: 'neutral' as Tone,
    help: i18n.t('forensic.delivery.notReportedHelp'),
  }
}

/** authFailureLabels names the mechanisms of the Auth-Failure field. */
const authFailureLabels: Record<string, MessageKey> = {
  dmarc: msg('forensic.authFailure.dmarc'),
  dkim: msg('forensic.authFailure.dkim'),
  spf: msg('forensic.authFailure.spf'),
  adsp: msg('forensic.authFailure.adsp'),
  bodyhash: msg('forensic.authFailure.bodyhash'),
  revoked: msg('forensic.authFailure.revoked'),
  signature: msg('forensic.authFailure.signature'),
}
export const authFailureLabel = (s: string) => (s in authFailureLabels ? i18n.t(authFailureLabels[s]) : s)
