import { fmtDate, fmtNumber, fmtPercent, ratio } from './format'
import { senderConcerning } from './senders'
import type { Domain, DomainStat, Sender, StatsSummary } from './types'

/** What a "Needs attention" item is about; the dashboard picks its icon and action from it. */
export type AttentionKind = 'senders' | 'pass-drop' | 'no-reports' | 'spf-note'

export interface AttentionItem {
  key: string
  kind: AttentionKind
  tone: 'critical' | 'warning' | 'info'
  title: string
  description: string
  /** The domain an item is about, for a link to it. */
  domainId?: string
}

/** Domains with fewer messages than this in either period are too small to call a drop. */
const minMessages = 20
/** A pass rate drop worth flagging, in points, when the rate ends below 90%. */
const minDrop = 0.05
/** Days without reports after which a domain is flagged: receivers report daily. */
export const staleDays = 7

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many)

/** listNames shows up to two names, then how many more. */
function listNames(names: string[]): string {
  if (names.length <= 2) return names.join(' and ')
  return `${names.slice(0, 2).join(', ')} and ${names.length - 2} more`
}

export interface AttentionInput {
  summary: StatsSummary
  senders: Sender[]
  /** Per-domain statistics of the period and of the one before. */
  domainStats: DomainStat[]
  previousDomainStats: DomainStat[]
  /** The domains in view, with their last report. */
  domains: Domain[]
  /** Length of the period, to name the previous one. */
  days: number
  now?: Date
}

/** attentionItems lists what needs a look, the most urgent first, and notes that explain the figures. */
export function attentionItems(input: AttentionInput): AttentionItem[] {
  const items: AttentionItem[] = []

  const failing = input.senders.filter((s) => !s.is_approved && senderConcerning(s) > 0)
  if (failing.length) {
    const messages = failing.reduce((n, s) => n + senderConcerning(s), 0)
    items.push({
      key: 'senders',
      kind: 'senders',
      tone: 'critical',
      title: `${fmtNumber(failing.length)} unapproved ${plural(failing.length, 'sender fails', 'senders fail')} DMARC`,
      description: `${listNames(failing.map((s) => s.name))} sent ${fmtNumber(messages)} failing ${plural(messages, 'message', 'messages')} using your domains.`,
    })
  }

  const previous = new Map(input.previousDomainStats.map((d) => [d.domain_id, d]))
  for (const d of input.domainStats) {
    const p = previous.get(d.domain_id)
    if (!p || d.messages < minMessages || p.messages < minMessages) continue
    const rate = ratio(d.compliant, d.messages)
    const before = ratio(p.compliant, p.messages)
    if (rate >= 0.9 || before - rate < minDrop) continue
    items.push({
      key: `drop-${d.domain_id}`,
      kind: 'pass-drop',
      tone: rate < 0.7 ? 'critical' : 'warning',
      title: `${d.domain} passes DMARC for ${fmtPercent(d.compliant, d.messages, 0)} of its mail`,
      description: `Down from ${fmtPercent(p.compliant, p.messages, 0)} in the previous ${input.days} days.`,
      domainId: d.domain_id,
    })
  }

  const cutoff = (input.now ?? new Date()).getTime() - staleDays * 86_400_000
  const stale = input.domains.filter((d) => !d.last_report_at || new Date(d.last_report_at).getTime() < cutoff)
  if (stale.length) {
    const unlinked = stale.filter((d) => d.sources.length === 0).length
    const forwarded = stale.some((d) => d.sources.some((l) => l.warning))
    const hint = forwarded
      ? 'Check the forwards of the domains linked to a mailbox by hand.'
      : unlinked
        ? 'Check that their rua address reaches a connected mailbox.'
        : 'Check that the connected mailbox still receives their reports.'
    const one = stale[0]
    items.push({
      key: 'no-reports',
      kind: 'no-reports',
      tone: 'warning',
      title:
        stale.length > 1
          ? `${stale.length} domains have had no reports for over a week`
          : one.last_report_at
            ? `${one.name} has had no reports since ${fmtDate(one.last_report_at)}`
            : `${one.name} has not received any reports yet`,
      description: stale.length > 1 ? `${listNames(stale.map((d) => d.name))}. ${hint}` : hint,
      domainId: stale.length === 1 ? one.id : undefined,
    })
  }

  const s = input.summary
  if (s.messages > 0 && ratio(s.compliant, s.messages) >= 0.9 && ratio(s.spf_aligned, s.messages) < 0.5) {
    items.push({
      key: 'spf-note',
      kind: 'spf-note',
      tone: 'info',
      title: 'Low SPF alignment is expected here',
      description: `${fmtPercent(s.compliant, s.messages)} of the mail passes DMARC, mostly through DKIM. Services that send with their own envelope domain do not align SPF, which is fine while DKIM aligns.`,
    })
  }
  return items
}
