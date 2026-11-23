import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'

import { api } from './api'
import type { OrgSummary } from './types'

/** Preset brand colours; any other #rrggbb is a custom one. */
export const brandPresets = ['#1f9e55', '#0d9488', '#2563eb', '#4f46e5', '#7c3aed', '#db2777', '#dc2626', '#ea580c', '#475569']

/** mix blends a #rrggbb colour towards white (amount > 0) or black (amount < 0). */
export function mix(hex: string, amount: number): string {
  const n = parseInt(hex.slice(1), 16)
  const target = amount > 0 ? 255 : 0
  const a = Math.abs(amount)
  const c = [n >> 16, (n >> 8) & 255, n & 255].map((v) => Math.round(v + (target - v) * a))
  return `#${c.map((v) => v.toString(16).padStart(2, '0')).join('')}`
}

/**
 * useBrandColor sets the organization's colour as the chart brand colour, lighter on dark backgrounds,
 * and restores the default when it has none.
 */
export function useBrandColor(color: string | null | undefined) {
  useEffect(() => {
    const s = document.documentElement.style
    if (color) {
      s.setProperty('--brand-light', color)
      s.setProperty('--brand-dark', mix(color, 0.25))
    } else {
      s.removeProperty('--brand-light')
      s.removeProperty('--brand-dark')
    }
  }, [color])
}

/**
 * useOrgLogo returns an object URL of the organization's logo, which is fetched with the access token. The query
 * is keyed by the logo URL, which changes with the logo, and shared by every component showing it.
 */
export function useOrgLogo(org: Pick<OrgSummary, 'logo_url'> | undefined): string | undefined {
  const path = org?.logo_url?.replace(/^\/api\/v1/, '')
  const logo = useQuery({
    queryKey: ['logo', path],
    queryFn: async () => URL.createObjectURL(await api.blob(path!)),
    enabled: !!path,
    staleTime: Infinity,
  })
  return path ? logo.data : undefined
}
