import { fmtDate, fmtPercent, ratio } from './format'
import i18n, { localized } from './i18n'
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

const listFmt = localized((l) => new Intl.ListFormat(l, { type: 'conjunction' }))

/** listNames shows up to two names, then how many more. */
function listNames(names: string[]): string {
  if (names.length <= 2) return listFmt().format(names)
  return i18n.t('attention.andMore', { names: names.slice(0, 2).join(', '), count: names.length - 2 })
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
      title: i18n.t('attention.senders', { count: failing.length }),
      description: i18n.t('attention.sendersHelp', { names: listNames(failing.map((s) => s.name)), count: messages }),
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
      title: i18n.t('attention.drop', { domain: d.domain, rate: fmtPercent(d.compliant, d.messages, 0) }),
      description: i18n.t('attention.dropHelp', { rate: fmtPercent(p.compliant, p.messages, 0), days: input.days }),
      domainId: d.domain_id,
    })
  }

  const cutoff = (input.now ?? new Date()).getTime() - staleDays * 86_400_000
  const stale = input.domains.filter((d) => !d.last_report_at || new Date(d.last_report_at).getTime() < cutoff)
  if (stale.length) {
    const unlinked = stale.filter((d) => d.sources.length === 0).length
    const forwarded = stale.some((d) => d.sources.some((l) => l.warning))
    const hint = forwarded
      ? i18n.t('attention.staleForwarded')
      : unlinked
        ? i18n.t('attention.staleUnlinked')
        : i18n.t('attention.staleMailbox')
    const one = stale[0]
    items.push({
      key: 'no-reports',
      kind: 'no-reports',
      tone: 'warning',
      title:
        stale.length > 1
          ? i18n.t('attention.staleMany', { count: stale.length })
          : one.last_report_at
            ? i18n.t('attention.staleSince', { domain: one.name, date: fmtDate(one.last_report_at) })
            : i18n.t('attention.staleNever', { domain: one.name }),
      description: stale.length > 1 ? i18n.t('attention.staleList', { names: listNames(stale.map((d) => d.name)), hint }) : hint,
      domainId: stale.length === 1 ? one.id : undefined,
    })
  }

  const s = input.summary
  if (s.messages > 0 && ratio(s.compliant, s.messages) >= 0.9 && ratio(s.spf_aligned, s.messages) < 0.5) {
    items.push({
      key: 'spf-note',
      kind: 'spf-note',
      tone: 'info',
      title: i18n.t('attention.spfNote'),
      description: i18n.t('attention.spfNoteHelp', { rate: fmtPercent(s.compliant, s.messages) }),
    })
  }
  return items
}
