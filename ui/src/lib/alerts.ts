import { useQuery } from '@tanstack/react-query'

import { api } from './api'
import { useOrg } from './hooks'
import { orgPath } from './nav'
import type { Alert, MissingReportsDetails, Page, PassRateDropDetails, RolloutReadyDetails, TLSFailureDetails } from './types'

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

/** alertLink returns the view an alert is about: a domain, a source or the report explorer. */
export function alertLink(orgId: string, a: Alert): string {
  switch (a.type) {
    case 'new_failing_sender':
      return `${orgPath(orgId, 'reports')}?days=7`
    case 'pass_rate_drop':
      return `${orgPath(orgId, '')}?domain=${(a.details as unknown as PassRateDropDetails).domain_id}`
    case 'missing_reports':
      return `${orgPath(orgId, 'reports')}?domain=${(a.details as unknown as MissingReportsDetails).domain_id}`
    case 'source_failure':
      return orgPath(orgId, 'sources')
    case 'dns_change':
      return orgPath(orgId, 'domains')
    case 'rollout_ready':
      return orgPath(orgId, `domains/${(a.details as unknown as RolloutReadyDetails).domain_id}`)
    case 'tls_failures':
      return `${orgPath(orgId, 'tls')}?days=7&domain=${(a.details as unknown as TLSFailureDetails).domain_id}`
  }
  return orgPath(orgId, 'alerts')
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
