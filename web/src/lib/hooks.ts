import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'
import { useParams, useSearchParams } from 'react-router'

import { api } from './api'
import { daysAgo } from './format'
import type { Domain, Me, PublicConfig, Role } from './types'

export const ConfigContext = createContext<PublicConfig | null>(null)

export function useConfig(): PublicConfig {
  const c = useContext(ConfigContext)
  if (!c) throw new Error('ConfigContext missing')
  return c
}

export function useMe() {
  return useQuery({ queryKey: ['me'], queryFn: () => api.get<Me>('/me') })
}

/** useOrg returns the organization selected in the URL and the caller's role. */
export function useOrg() {
  const { orgId = '' } = useParams()
  const me = useMe()
  const org = me.data?.orgs.find((o) => o.id === orgId)
  const role: Role = org?.role ?? 'viewer'
  return {
    orgId,
    org,
    role,
    canAdmin: role === 'admin' || role === 'owner',
    isOwner: role === 'owner',
    base: `/orgs/${orgId}`,
  }
}

export const rangePresets = [
  { label: 'Last 7 days', days: 7 },
  { label: 'Last 30 days', days: 30 },
  { label: 'Last 90 days', days: 90 },
  { label: 'Last 12 months', days: 365 },
]

/** useFilters keeps the domain and date range in the URL so views are shareable. */
export function useFilters() {
  const [params, setParams] = useSearchParams()
  const days = Number(params.get('days') ?? 30)
  const domainId = params.get('domain') ?? ''
  const from = daysAgo(days - 1)
  const to = daysAgo(0)
  const update = (next: { days?: number; domain?: string }) => {
    const p = new URLSearchParams(params)
    if (next.days !== undefined) p.set('days', String(next.days))
    if (next.domain !== undefined) {
      if (next.domain) p.set('domain', next.domain)
      else p.delete('domain')
    }
    p.delete('offset')
    setParams(p, { replace: true })
  }
  return { days, domainId, from, to, update, query: { from, to, domain_id: domainId } }
}

export function useDomains() {
  const { orgId, base } = useOrg()
  return useQuery({ queryKey: ['domains', orgId], queryFn: () => api.get<Domain[]>(`${base}/domains`) })
}
