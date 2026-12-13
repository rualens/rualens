import i18n from './i18n'
import type { DNSProviderField } from './types'

// Field keys are snake_case, which the key types read as i18next contexts.
const tr = i18n.t as unknown as (key: string) => string

/** dnsFieldLabel names a field of a DNS provider in the current language, or as the API does for an unknown one. */
export function dnsFieldLabel(kind: string, f: DNSProviderField): string {
  return i18n.exists(`dnsField.${kind}.${f.key}.label`) ? tr(`dnsField.${kind}.${f.key}.label`) : f.label
}

/** dnsFieldHelp says where to find the value of a field, in the current language when the UI knows the field. */
export function dnsFieldHelp(kind: string, f: DNSProviderField): string | undefined {
  if (!f.help) return undefined
  return i18n.exists(`dnsField.${kind}.${f.key}.help`) ? tr(`dnsField.${kind}.${f.key}.help`) : f.help
}
