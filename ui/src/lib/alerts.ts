import { useQuery } from '@tanstack/react-query'

import type { Tone } from '../components/ui'
import { api } from './api'
import { useOrg } from './hooks'
import { orgPath } from './nav'
import { fmtDate, fmtDateTime, fmtNumber } from './format'
import type {
  Alert,
  DNSChangeDetails,
  MissingReportsDetails,
  NewSenderDetails,
  Page,
  PassRateDropDetails,
  RolloutReadyDetails,
  SourceFailureDetails,
  TLSFailureDetails,
} from './types'

/** Human names of the alert types, in display order. */
export const alertTypes: Record<string, string> = {
  new_failing_sender: 'New failing sender',
  pass_rate_drop: 'Pass rate drop',
  missing_reports: 'Missing reports',
  source_failure: 'Source failure',
  dns_change: 'DNS record change',
  rollout_ready: 'Ready for the next policy step',
  tls_failures: 'TLS failures',
}

export const alertTypeLabel = (type: string) => alertTypes[type] ?? type

/** What each alert type watches, for the rule settings. */
export const alertDescriptions: Record<string, string> = {
  new_failing_sender: 'An IP not seen recently sends mail failing DMARC on the last complete day.',
  pass_rate_drop: "A domain's DMARC pass rate on the last complete day falls below its rate over the previous 7 days.",
  missing_reports: 'A domain that received aggregate reports stops receiving them.',
  source_failure: 'A report source keeps failing, e.g. because of expired credentials.',
  dns_change: 'The DMARC or SPF record of a domain changes, appears or disappears.',
  rollout_ready: 'A domain meets the criteria for the next step of its DMARC policy rollout.',
  tls_failures: 'Too many senders could not deliver mail to a domain over TLS on the last complete day, according to TLS reports.',
}

export interface AlertParam {
  key: string
  label: string
  min: number
  max: number
}

/** Thresholds of each alert type, matching the params the API validates. */
export const alertParams: Record<string, AlertParam[]> = {
  new_failing_sender: [
    { key: 'min_messages', label: 'Minimum failing messages in a day', min: 1, max: 1_000_000 },
    { key: 'lookback_days', label: 'Days an IP counts as known', min: 1, max: 365 },
  ],
  pass_rate_drop: [
    { key: 'drop_points', label: 'Minimum drop (percentage points)', min: 1, max: 100 },
    { key: 'min_messages', label: 'Minimum messages in the day and the week before', min: 1, max: 100_000_000 },
  ],
  missing_reports: [{ key: 'days', label: 'Days without reports', min: 1, max: 90 }],
  source_failure: [{ key: 'hours', label: 'Hours without a successful fetch', min: 1, max: 720 }],
  dns_change: [{ key: 'hours', label: 'Hours an alert stays open after a change', min: 1, max: 168 }],
  rollout_ready: [],
  tls_failures: [
    { key: 'failure_percent', label: 'Failed sessions (percent)', min: 1, max: 100 },
    { key: 'min_sessions', label: 'Minimum sessions in the day', min: 1, max: 100_000_000 },
  ],
}

/** How serious each alert type is while open. */
export const alertSeverity: Record<string, Tone> = {
  new_failing_sender: 'critical',
  source_failure: 'critical',
  pass_rate_drop: 'warning',
  missing_reports: 'warning',
  tls_failures: 'warning',
  dns_change: 'info',
  rollout_ready: 'info',
}

/** alertDetails returns the details of an alert as its type's shape. */
export const alertDetails = <T>(a: Alert) => a.details as unknown as T

/** alertObject names what an alert is about: a domain, a source or the domains a sender used. */
export function alertObject(a: Alert): string {
  const d = a.details as { domain?: string; domains?: string[]; name?: string }
  if (a.type === 'source_failure') return d.name ?? ''
  return d.domain ?? d.domains?.join(', ') ?? ''
}

const pct = (n: number) => `${n.toFixed(1)}%`
const day = (s: string) => fmtDate(`${s}T12:00:00Z`)
const plural = (n: number, one: string, many = `${one}s`) => `${fmtNumber(n)} ${n === 1 ? one : many}`

/** alertStory says in a sentence what happened, from the alert's details. */
export function alertStory(a: Alert): string {
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      return `A server not seen recently, ${d.ip}${d.ptr ? ` (${d.ptr})` : ''}, sent ${plural(d.messages, 'message')} as ${d.domains.join(', ')} on ${day(d.day)}, and all of them failed DMARC.`
    }
    case 'pass_rate_drop': {
      const d = alertDetails<PassRateDropDetails>(a)
      return `On ${day(d.day)}, ${pct(d.pass_rate)} of the mail of ${d.domain} passed DMARC, ${(d.baseline_rate - d.pass_rate).toFixed(1)} points below its rate over the previous 7 days.`
    }
    case 'missing_reports': {
      const d = alertDetails<MissingReportsDetails>(a)
      return `The latest aggregate report for ${d.domain} covers mail up to ${fmtDate(d.last_report_end)}. Receivers send one a day while the domain sends mail and its DMARC record has a rua address.`
    }
    case 'source_failure': {
      const d = alertDetails<SourceFailureDetails>(a)
      return d.last_success_at
        ? `The source ${d.name} has not fetched reports since ${fmtDateTime(d.last_success_at)}: every check since failed.`
        : `The source ${d.name} has never fetched reports: every check failed.`
    }
    case 'dns_change': {
      const d = alertDetails<DNSChangeDetails>(a)
      const what = `The ${d.record_type.toUpperCase()} record${d.name ? ` ${d.name}` : ''} of ${d.domain}`
      if (!d.previous.length) return `${what} was published.`
      if (!d.current.length) return `${what} was removed.`
      return `${what} changed.`
    }
    case 'rollout_ready': {
      const d = alertDetails<RolloutReadyDetails>(a)
      return `${d.domain} meets the criteria for the next step of its DMARC policy rollout: p=${d.next.policy}${d.next.pct < 100 ? ` on ${d.next.pct}% of the mail` : ''}.`
    }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      return `On ${day(d.day)}, ${plural(d.failed, 'TLS session')} of ${fmtNumber(d.sessions)} to ${d.domain} failed (${pct(d.failure_rate)}), so those senders could not deliver mail over TLS.`
    }
  }
  return a.summary
}

/** alertTarget returns the exact object an alert is about: a sender, a domain, its DNS history, a source. */
export function alertTarget(orgId: string, a: Alert): { label: string; to: string } {
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      const range = `from=${d.day}&to=${d.day}`
      return d.sender_key
        ? { label: 'Open sender', to: `${orgPath(orgId, 'senders')}?${range}&sender=${encodeURIComponent(d.sender_key)}` }
        : { label: 'Find sender', to: `${orgPath(orgId, 'senders')}?${range}&q=${encodeURIComponent(d.ip)}` }
    }
    case 'source_failure':
      return { label: 'Open source', to: `${orgPath(orgId, 'sources')}?edit=${alertDetails<SourceFailureDetails>(a).source_id}` }
    case 'dns_change':
      return { label: 'Open DNS history', to: `${orgPath(orgId, `domains/${alertDetails<DNSChangeDetails>(a).domain_id}`)}?tab=history` }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      return { label: 'Open TLS reports', to: `${orgPath(orgId, 'tls')}?from=${d.day}&to=${d.day}&domain=${d.domain_id}` }
    }
    case 'pass_rate_drop':
    case 'missing_reports':
    case 'rollout_ready':
      return { label: 'Open domain', to: orgPath(orgId, `domains/${(a.details as { domain_id: string }).domain_id}`) }
  }
  return { label: 'Open alerts', to: orgPath(orgId, 'alerts') }
}

/** useOpenAlertCount returns the number of open alerts, refreshed every few minutes. */
export function useOpenAlertCount() {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['alerts', orgId, 'open-count'],
    queryFn: () => api.get<Page<Alert>>(`${base}/alerts?state=open&limit=1`),
    select: (p) => p.total,
    refetchInterval: 5 * 60_000,
    enabled: !!orgId,
  })
}
