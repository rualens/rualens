import i18n, { msg, type MessageKey } from './i18n'
import type { DNSProvider, DNSProviderGroup } from './types'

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
