import { createContext, useContext } from 'react'

import type { DNSConnection } from './types'

export interface DNSFixState {
  domainId: string
  /** The organization's DNS connections; empty for users who cannot apply fixes. */
  connections: DNSConnection[]
  /** Keys of the fixes applied since the page opened, which resolvers may not show yet. */
  applied: Set<string>
  markApplied: (key: string) => void
}

/** DNSFixContext lets the findings of a domain's DNS checks apply their fixes through a DNS provider. */
export const DNSFixContext = createContext<DNSFixState | null>(null)

export const useDNSFix = () => useContext(DNSFixContext)

/** fixKey identifies a suggested change. */
export const fixKey = (name: string, old: string, value: string) => JSON.stringify([name, old, value])
