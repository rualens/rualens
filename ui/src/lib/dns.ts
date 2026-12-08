import i18n, { msg, type MessageKey } from './i18n'
import type { DNSConnection, DNSProvider, DNSProviderGroup } from './types'

const groupLabels: Record<DNSProviderGroup, MessageKey> = {
  cloud: msg('dnsPage.group.cloud'),
  managed: msg('dnsPage.group.managed'),
  hosting: msg('dnsPage.group.hosting'),
  registrar: msg('dnsPage.group.registrar'),
  self_hosted: msg('dnsPage.group.selfHosted'),
}

/** dnsGroupLabel names a group of DNS providers in the UI language. */
export const dnsGroupLabel = (g: DNSProviderGroup) => i18n.t(groupLabels[g])

/** dnsProviderName is the name of a DNS provider, or its id when this version does not know it. */
export const dnsProviderName = (providers: DNSProvider[], id: string) => providers.find((p) => p.id === id)?.name ?? id

/** parseZones splits zones entered one per line, or separated by commas or spaces, into names without a final dot. */
export const parseZones = (s: string) =>
  [...new Set(s.split(/[\s,;]+/).map((z) => z.trim().toLowerCase().replace(/\.$/, '')).filter(Boolean))]

/** matchZone returns the longest of zones holding name, or '' when none does. */
export function matchZone(zones: string[], name: string): string {
  const n = name.toLowerCase().replace(/\.$/, '')
  return zones.reduce((best, z) => ((n === z || n.endsWith(`.${z}`)) && z.length > best.length ? z : best), '')
}

/** connectionFor returns the DNS connection serving a record name, with its zone, like the API picks it. */
export function connectionFor(conns: DNSConnection[], name: string): { conn: DNSConnection; zone: string } | undefined {
  let found: { conn: DNSConnection; zone: string } | undefined
  for (const conn of conns) {
    const zone = matchZone(conn.zones, name)
    if (zone && zone.length > (found?.zone.length ?? 0)) found = { conn, zone }
  }
  return found
}
