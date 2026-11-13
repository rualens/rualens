import { useQuery } from '@tanstack/react-query'

import { api } from './api'
import { useOrg } from './hooks'
import { orgPath } from './nav'
import type { Alert, MissingReportsDetails, Page, PassRateDropDetails } from './types'

/** Human names of the alert types, in display order. */
export const alertTypes: Record<string, string> = {
  new_failing_sender: 'New failing sender',
  pass_rate_drop: 'Pass rate drop',
  missing_reports: 'Missing reports',
  source_failure: 'Source failure',
  dns_change: 'DNS record change',
}

export const alertTypeLabel = (type: string) => alertTypes[type] ?? type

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
