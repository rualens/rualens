import { useQuery } from '@tanstack/react-query'

import type { Tone } from '../components/ui'
import { api } from './api'
import { useOrg } from './hooks'
import { orgPath } from './nav'
import { fmtDate, fmtDateTime, fmtRate } from './format'
import i18n, { msg, type MessageKey } from './i18n'
import type {
  Alert,
  DKIMRotationDetails,
  DNSChangeDetails,
  FirstReportDetails,
  MissingReportsDetails,
  NewSenderDetails,
  Page,
  PassRateDropDetails,
  RolloutReadyDetails,
  SourceFailureDetails,
  TLSFailureDetails,
  TokenExpiryDetails,
} from './types'

/** The names of the alert types, in display order. */
const typeLabels: Record<string, MessageKey> = {
  new_failing_sender: msg('alerts.type.new_failing_sender'),
  pass_rate_drop: msg('alerts.type.pass_rate_drop'),
  missing_reports: msg('alerts.type.missing_reports'),
  source_failure: msg('alerts.type.source_failure'),
  dns_change: msg('alerts.type.dns_change'),
  rollout_ready: msg('alerts.type.rollout_ready'),
  tls_failures: msg('alerts.type.tls_failures'),
  first_report_missing: msg('alerts.type.first_report_missing'),
  dkim_rotation: msg('alerts.type.dkim_rotation'),
  token_expiry: msg('alerts.type.token_expiry'),
}

/** The alert types, in display order. */
export const alertTypes = Object.keys(typeLabels)

export const alertTypeLabel = (type: string) => (typeLabels[type] ? i18n.t(typeLabels[type]) : type)

/** The sections of the rules page: what the reports and DNS records show, or RuaLens itself. */
export type AlertGroup = 'data' | 'system'

/** The section of each alert type; a type missing here, as from a newer API, is shown with the data. */
const alertGroups: Record<string, AlertGroup> = {
  new_failing_sender: 'data',
  pass_rate_drop: 'data',
  missing_reports: 'data',
  first_report_missing: 'data',
  tls_failures: 'data',
  dns_change: 'data',
  dkim_rotation: 'data',
  rollout_ready: 'data',
  source_failure: 'system',
  token_expiry: 'system',
}

export const alertGroup = (type: string): AlertGroup => alertGroups[type] ?? 'data'

/** What each alert type watches, for the rule settings. */
const descriptions: Record<string, MessageKey> = {
  new_failing_sender: msg('alerts.typeHelp.new_failing_sender'),
  pass_rate_drop: msg('alerts.typeHelp.pass_rate_drop'),
  missing_reports: msg('alerts.typeHelp.missing_reports'),
  source_failure: msg('alerts.typeHelp.source_failure'),
  dns_change: msg('alerts.typeHelp.dns_change'),
  rollout_ready: msg('alerts.typeHelp.rollout_ready'),
  tls_failures: msg('alerts.typeHelp.tls_failures'),
  first_report_missing: msg('alerts.typeHelp.first_report_missing'),
  dkim_rotation: msg('alerts.typeHelp.dkim_rotation'),
  token_expiry: msg('alerts.typeHelp.token_expiry'),
}

export const alertDescription = (type: string) => (descriptions[type] ? i18n.t(descriptions[type]) : '')

export interface AlertParam {
  key: string
  label: MessageKey
  min: number
  max: number
}

/** Thresholds of each alert type, matching the params the API validates. */
export const alertParams: Record<string, AlertParam[]> = {
  new_failing_sender: [
    { key: 'min_messages', label: msg('alerts.param.minFailing'), min: 1, max: 1_000_000 },
    { key: 'lookback_days', label: msg('alerts.param.lookbackDays'), min: 1, max: 365 },
  ],
  pass_rate_drop: [
    { key: 'drop_points', label: msg('alerts.param.dropPoints'), min: 1, max: 100 },
    { key: 'min_messages', label: msg('alerts.param.minMessages'), min: 1, max: 100_000_000 },
  ],
  missing_reports: [{ key: 'days', label: msg('alerts.param.days'), min: 1, max: 90 }],
  source_failure: [{ key: 'hours', label: msg('alerts.param.sourceHours'), min: 1, max: 720 }],
  dns_change: [{ key: 'hours', label: msg('alerts.param.dnsHours'), min: 1, max: 168 }],
  rollout_ready: [],
  tls_failures: [
    { key: 'failure_percent', label: msg('alerts.param.failurePercent'), min: 1, max: 100 },
    { key: 'min_sessions', label: msg('alerts.param.minSessions'), min: 1, max: 100_000_000 },
  ],
  first_report_missing: [{ key: 'days', label: msg('alerts.param.firstReportDays'), min: 1, max: 30 }],
  dkim_rotation: [
    { key: 'months', label: msg('alerts.param.keyMonths'), min: 1, max: 60 },
    { key: 'gone_days', label: msg('alerts.param.goneDays'), min: 7, max: 60 },
  ],
  token_expiry: [{ key: 'days', label: msg('alerts.param.tokenDays'), min: 1, max: 60 }],
}

/** How serious each alert type is while open. */
export const alertSeverity: Record<string, Tone> = {
  new_failing_sender: 'critical',
  source_failure: 'critical',
  pass_rate_drop: 'warning',
  missing_reports: 'warning',
  first_report_missing: 'warning',
  tls_failures: 'warning',
  dns_change: 'info',
  rollout_ready: 'info',
  dkim_rotation: 'info',
  token_expiry: 'warning',
}

/** alertDetails returns the details of an alert as its type's shape. */
export const alertDetails = <T>(a: Alert) => a.details as unknown as T

/** alertObject names what an alert is about: a domain, a source or the domains a sender used. */
export function alertObject(a: Alert): string {
  const d = a.details as { domain?: string; domains?: string[]; name?: string }
  if (a.type === 'source_failure' || a.type === 'token_expiry') return d.name ?? ''
  return d.domain ?? d.domains?.join(', ') ?? ''
}

const pct = (n: number) => fmtRate(n)
const day = (s: string) => fmtDate(`${s}T12:00:00Z`)

/** alertSummary is an alert's one-line title in the UI language, from its details; the API's English one is the fallback. */
export function alertSummary(a: Alert): string {
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      return i18n.t('alerts.summary.newSender', { host: d.ptr || d.ip, domains: d.domains.join(', '), count: d.messages, day: day(d.day) })
    }
    case 'pass_rate_drop': {
      const d = alertDetails<PassRateDropDetails>(a)
      return i18n.t('alerts.summary.passRateDrop', { domain: d.domain, from: pct(d.baseline_rate), to: pct(d.pass_rate), day: day(d.day) })
    }
    case 'missing_reports': {
      const d = alertDetails<MissingReportsDetails>(a)
      return i18n.t('alerts.summary.missingReports', { domain: d.domain, date: fmtDate(d.last_report_end) })
    }
    case 'first_report_missing': {
      const d = alertDetails<FirstReportDetails>(a)
      return i18n.t('alerts.summary.firstReportMissing', { domain: d.domain, date: fmtDate(d.added_at) })
    }
    case 'source_failure': {
      const d = alertDetails<SourceFailureDetails>(a)
      return d.last_success_at
        ? i18n.t('alerts.summary.sourceFailure', { name: d.name, date: fmtDate(d.last_success_at) })
        : i18n.t('alerts.summary.sourceNever', { name: d.name })
    }
    case 'token_expiry': {
      const d = alertDetails<TokenExpiryDetails>(a)
      return i18n.t('alerts.summary.tokenExpiry', { name: d.name, date: fmtDate(d.expires_at) })
    }
    case 'dns_change': {
      const d = alertDetails<DNSChangeDetails>(a)
      const p = { type: d.record_type.toUpperCase(), domain: d.domain }
      if (!d.previous.length) return i18n.t('alerts.summary.dnsPublished', p)
      if (!d.current.length) return i18n.t('alerts.summary.dnsRemoved', p)
      return i18n.t('alerts.summary.dnsChanged', p)
    }
    case 'rollout_ready': {
      const d = alertDetails<RolloutReadyDetails>(a)
      return i18n.t('alerts.summary.rolloutReady', { domain: d.domain, policy: d.next.policy, pct: d.next.pct })
    }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      return i18n.t('alerts.summary.tlsFailures', { rate: pct(d.failure_rate), domain: d.domain, day: day(d.day) })
    }
    case 'dkim_rotation': {
      const d = alertDetails<DKIMRotationDetails>(a)
      return d.reason === 'selector_gone'
        ? i18n.t('alerts.summary.dkimSelectorGone', { selector: d.selector, domain: d.domain, date: fmtDate(d.last_seen ?? '') })
        : i18n.t('alerts.summary.dkimKeyOld', { selector: d.selector, domain: d.domain, date: fmtDate(d.key_since ?? '') })
    }
  }
  return a.summary
}

/** alertStory says in a sentence what happened, from the alert's details. */
export function alertStory(a: Alert): string {
  switch (a.type) {
    case 'new_failing_sender': {
      const d = alertDetails<NewSenderDetails>(a)
      return i18n.t('alerts.story.newSender', {
        server: d.ptr ? `${d.ip} (${d.ptr})` : d.ip,
        count: d.messages,
        domains: d.domains.join(', '),
        day: day(d.day),
      })
    }
    case 'pass_rate_drop': {
      const d = alertDetails<PassRateDropDetails>(a)
      return i18n.t('alerts.story.passRateDrop', {
        day: day(d.day),
        rate: pct(d.pass_rate),
        domain: d.domain,
        points: Math.round((d.baseline_rate - d.pass_rate) * 10) / 10,
      })
    }
    case 'missing_reports': {
      const d = alertDetails<MissingReportsDetails>(a)
      return i18n.t('alerts.story.missingReports', { domain: d.domain, date: fmtDate(d.last_report_end) })
    }
    case 'first_report_missing': {
      const d = alertDetails<FirstReportDetails>(a)
      return i18n.t('alerts.story.firstReportMissing', { domain: d.domain, date: fmtDate(d.added_at) })
    }
    case 'source_failure': {
      const d = alertDetails<SourceFailureDetails>(a)
      return d.last_success_at
        ? i18n.t('alerts.story.sourceFailure', { name: d.name, date: fmtDateTime(d.last_success_at) })
        : i18n.t('alerts.story.sourceNever', { name: d.name })
    }
    case 'token_expiry': {
      const d = alertDetails<TokenExpiryDetails>(a)
      return i18n.t('alerts.story.tokenExpiry', { name: d.name, date: fmtDateTime(d.expires_at) })
    }
    case 'dns_change': {
      const d = alertDetails<DNSChangeDetails>(a)
      const record = d.name
        ? i18n.t('alerts.story.dnsRecordNamed', { type: d.record_type.toUpperCase(), name: d.name, domain: d.domain })
        : i18n.t('alerts.story.dnsRecord', { type: d.record_type.toUpperCase(), domain: d.domain })
      if (!d.previous.length) return i18n.t('alerts.story.dnsPublished', { record })
      if (!d.current.length) return i18n.t('alerts.story.dnsRemoved', { record })
      return i18n.t('alerts.story.dnsChanged', { record })
    }
    case 'rollout_ready': {
      const d = alertDetails<RolloutReadyDetails>(a)
      return d.next.pct < 100
        ? i18n.t('alerts.story.rolloutReadyPct', { domain: d.domain, policy: d.next.policy, pct: d.next.pct })
        : i18n.t('alerts.story.rolloutReady', { domain: d.domain, policy: d.next.policy })
    }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      return i18n.t('alerts.story.tlsFailures', {
        day: day(d.day),
        count: d.failed,
        sessions: d.sessions,
        domain: d.domain,
        rate: pct(d.failure_rate),
      })
    }
    case 'dkim_rotation': {
      const d = alertDetails<DKIMRotationDetails>(a)
      if (d.reason === 'selector_gone')
        return i18n.t('alerts.story.dkimSelectorGone', { selector: d.selector, domain: d.domain, date: fmtDate(d.last_seen ?? '') })
      return i18n.t(d.key_changed ? 'alerts.story.dkimKeyOld' : 'alerts.story.dkimKeyOldTracked', {
        selector: d.selector,
        domain: d.domain,
        date: fmtDate(d.key_since ?? ''),
        months: d.months ?? 12,
      })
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
        ? { label: i18n.t('alerts.target.sender'), to: `${orgPath(orgId, 'senders')}?${range}&sender=${encodeURIComponent(d.sender_key)}` }
        : { label: i18n.t('alerts.target.findSender'), to: `${orgPath(orgId, 'senders')}?${range}&q=${encodeURIComponent(d.ip)}` }
    }
    case 'source_failure':
      return { label: i18n.t('alerts.target.source'), to: `${orgPath(orgId, 'sources')}?edit=${alertDetails<SourceFailureDetails>(a).source_id}` }
    case 'token_expiry':
      return { label: i18n.t('alerts.target.tokens'), to: orgPath(orgId, 'settings/access') }
    case 'dns_change':
      return { label: i18n.t('alerts.target.dnsHistory'), to: `${orgPath(orgId, `domains/${alertDetails<DNSChangeDetails>(a).domain_id}`)}?tab=history` }
    case 'dkim_rotation':
      return { label: i18n.t('alerts.target.dnsRecords'), to: `${orgPath(orgId, `domains/${alertDetails<DKIMRotationDetails>(a).domain_id}`)}?tab=dns` }
    case 'tls_failures': {
      const d = alertDetails<TLSFailureDetails>(a)
      return { label: i18n.t('alerts.target.tls'), to: `${orgPath(orgId, 'tls')}?from=${d.day}&to=${d.day}&domain=${d.domain_id}` }
    }
    case 'pass_rate_drop':
    case 'missing_reports':
    case 'first_report_missing':
    case 'rollout_ready':
      return { label: i18n.t('dashboard.openDomain'), to: orgPath(orgId, `domains/${(a.details as { domain_id: string }).domain_id}`) }
  }
  return { label: i18n.t('alerts.target.alerts'), to: orgPath(orgId, 'alerts') }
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
