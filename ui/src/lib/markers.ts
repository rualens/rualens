import { useQuery } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'

import { api, qs } from './api'
import { useOrg } from './hooks'
import i18n from './i18n'
import type { OrgDNSChange } from './types'

/** ChartMarker marks an event on a day of a chart: a DNS change, or a step of the DMARC policy. */
export interface ChartMarker {
  day: string
  /** Short text on the chart. */
  label: string
  /** The event in a sentence, for the tooltip. */
  detail: string
  policy: boolean
}

/** dmarcPolicy returns the policy of a single DMARC record, as p and pct, or undefined. */
function dmarcPolicy(records: string[] | null): { p: string; pct: string } | undefined {
  if (records?.length !== 1) return undefined
  const tags = new Map(
    records[0].split(';').flatMap((part) => {
      const i = part.indexOf('=')
      return i < 0 ? [] : [[part.slice(0, i).trim().toLowerCase(), part.slice(i + 1).trim().toLowerCase()] as const]
    }),
  )
  const p = tags.get('p')
  return p ? { p, pct: tags.get('pct') ?? '100' } : undefined
}

const policyText = (x: { p: string; pct: string }) => (x.pct === '100' ? `p=${x.p}` : `p=${x.p} pct=${x.pct}`)

/**
 * changeMarkers turns DNS changes into chart markers: a change of the DMARC policy (p or pct) is a policy step, any
 * other change of a tracked record a DNS change. withDomain names the domain, for charts of several domains.
 */
export function changeMarkers(changes: OrgDNSChange[], withDomain: boolean): ChartMarker[] {
  return changes.map((c) => {
    const day = c.changed_at.slice(0, 10)
    const record = c.name ? `${c.label} ${c.name}` : c.label
    const before = c.record_type === 'dmarc' ? dmarcPolicy(c.previous) : undefined
    const after = c.record_type === 'dmarc' ? dmarcPolicy(c.current) : undefined
    if (after && (!before || before.p !== after.p || before.pct !== after.pct)) {
      const to = policyText(after)
      const detail = before
        ? i18n.t('charts.marker.policyChanged', { domain: c.domain, from: policyText(before), to })
        : i18n.t('charts.marker.policySet', { domain: c.domain, to })
      return { day, label: withDomain ? `${c.domain} ${to}` : to, detail, policy: true }
    }
    const key = !c.previous?.length ? 'published' : !c.current.length ? 'removed' : 'changed'
    return {
      day,
      label: withDomain ? `${c.domain} ${record}` : i18n.t('domain.recordChanged', { record }),
      detail: i18n.t(`charts.marker.${key}`, { record, domain: c.domain }),
      policy: false,
    }
  })
}

/** useChangeMarkers fetches the DNS changes of a period, of the given domains or all of them, as chart markers. */
export function useChangeMarkers(query: { from: string; to: string; domain_id?: string | string[] }, withDomain: boolean) {
  const { orgId, base } = useOrg()
  const q = qs(query)
  const changes = useQuery({
    queryKey: ['dns-changes', orgId, q],
    queryFn: () => api.get<OrgDNSChange[]>(`${base}/dns-changes${q}`),
    staleTime: 5 * 60_000,
  })
  return changes.data ? changeMarkers(changes.data, withDomain) : undefined
}

const narrowQuery = '(max-width: 639px)'

function subscribeNarrow(onChange: () => void) {
  const m = window.matchMedia(narrowQuery)
  m.addEventListener('change', onChange)
  return () => m.removeEventListener('change', onChange)
}

/** useNarrow reports whether the screen is narrow, where marker labels would cover the chart. */
export const useNarrow = () => useSyncExternalStore(subscribeNarrow, () => window.matchMedia(narrowQuery).matches)
