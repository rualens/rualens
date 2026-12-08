import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'
import { useParams, useSearchParams } from 'react-router'

import { api, fetchConfig } from './api'
import { defaultPeriod as fallbackPeriod, parsePeriod } from './filters'
import type { DNSProvider, Domain, DomainOnboarding, Me, PublicConfig, Role } from './types'

export const ConfigContext = createContext<PublicConfig | null>(null)

/**
 * useConfig returns the public configuration: the one loaded at startup, refreshed when a change to the
 * instance settings invalidates ['config'].
 */
export function useConfig(): PublicConfig {
  const c = useContext(ConfigContext)
  if (!c) throw new Error('ConfigContext missing')
  return useQuery({ queryKey: ['config'], queryFn: fetchConfig, initialData: c, staleTime: Infinity }).data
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

/**
 * useFilters keeps the period and the selected domains in the URL, so views are shareable and the
 * filters follow the user from page to page.
 */
export function useFilters() {
  const [params, setParams] = useSearchParams()
  // The organization's default period applies when the URL names none.
  const defaultPeriod = useOrg().org?.default_period ?? fallbackPeriod
  const period = parsePeriod(params, defaultPeriod)
  const domainIds = params.getAll('domain').filter(Boolean)
  const update = (next: { period?: string; from?: string; to?: string; domains?: string[]; domain?: string }) => {
    const p = new URLSearchParams(params)
    if (next.period !== undefined) {
      for (const k of ['period', 'days', 'from', 'to']) p.delete(k)
      if (next.period !== defaultPeriod) p.set('period', next.period)
    }
    if (next.from && next.to) {
      for (const k of ['period', 'days']) p.delete(k)
      p.set('from', next.from)
      p.set('to', next.to)
    }
    const domains = next.domain !== undefined ? (next.domain ? [next.domain] : []) : next.domains
    if (domains) {
      p.delete('domain')
      domains.forEach((d) => p.append('domain', d))
    }
    p.delete('offset')
    setParams(p, { replace: true })
  }
  const reset = () => update({ period: defaultPeriod, domains: [] })
  return {
    period,
    from: period.from,
    to: period.to,
    domainIds,
    /** The selected domain when exactly one is selected. */
    domainId: domainIds.length === 1 ? domainIds[0] : '',
    /** How many global filters differ from their default. */
    active: (period.key !== defaultPeriod ? 1 : 0) + (domainIds.length ? 1 : 0),
    update,
    reset,
    query: { from: period.from, to: period.to, domain_id: domainIds },
  }
}

/** useDNSProviders returns the DNS providers RuaLens can connect to, which change only with a release. */
export function useDNSProviders() {
  const { orgId, base } = useOrg()
  return useQuery({ queryKey: ['dns-providers', orgId], queryFn: () => api.get<DNSProvider[]>(`${base}/dns-providers`), staleTime: Infinity })
}

/** useDomainOnboarding returns the steps towards a domain's first report; enabled is false once it arrived. */
export function useDomainOnboarding(domainId: string, enabled = true) {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['onboarding', orgId, domainId],
    queryFn: () => api.get<DomainOnboarding>(`${base}/domains/${domainId}/onboarding`),
    enabled,
  })
}

export function useDomains() {
  const { orgId, base } = useOrg()
  return useQuery({ queryKey: ['domains', orgId], queryFn: () => api.get<Domain[]>(`${base}/domains`) })
}
