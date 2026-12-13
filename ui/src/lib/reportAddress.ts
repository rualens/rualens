import type { DNSFinding } from './types'

/** The DMARC findings whose fix follows the report address the user chooses. */
export const reportAddressCodes = new Set(['dmarc_missing', 'dmarc_rua_missing'])

/** The finding that suggests the authorization record of the sources' address, which the address field replaces. */
export const authorizationCode = 'report_destination_suggested'

/** isReportAddressFinding tells whether a finding's fix takes the report address the user chooses. */
export const isReportAddressFinding = (f: DNSFinding) => !!f.code && reportAddressCodes.has(f.code) && !!f.fix_name

/** normalizeAddress returns an address as the API stores it in a rua tag: trimmed, lower case, without mailto:. */
export const normalizeAddress = (s: string) => s.trim().toLowerCase().replace(/^mailto:/, '')

export const validAddress = (s: string) => /^[^\s@,;!]+@[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(s)

/**
 * addRUA returns the DMARC record with uri among its aggregate report destinations: added to an empty rua tag, or as a
 * new rua tag after p. It matches the core's dnscheck.AddRUA for records without a rua address, the only ones the
 * findings above fix, so that the record applied is the one the API suggests.
 */
export function addRUA(record: string, uri: string): string {
  const parts = record.split(';')
  for (let i = 0; i < parts.length; i++) {
    const at = parts[i].indexOf('=')
    if (at < 0 || parts[i].slice(0, at).trim().toLowerCase() !== 'rua') continue
    const v = parts[i].slice(at + 1).trim()
    parts[i] = parts[i].trimEnd() + (v === '' ? uri : `,${uri}`)
    return parts.join(';')
  }
  const tags: [string, string][] = []
  for (const part of parts) {
    const at = part.indexOf('=')
    const k = part.slice(0, at).trim()
    if (at >= 0 && k !== '') tags.push([k, part.slice(at + 1).trim()])
  }
  const p = tags.findIndex(([k]) => k.toLowerCase() === 'p') + 1
  tags.splice(Math.max(p, Math.min(1, tags.length)), 0, ['rua', uri])
  return tags.map(([k, v]) => `${k}=${v}`).join('; ')
}

/** reportAddressFix returns the DMARC record a finding suggests with the address, if any, and its authorization. */
export function reportAddressFix(f: DNSFinding, address: string) {
  const domain = f.fix_name!.replace(/^_dmarc\./, '')
  const uri = address ? `mailto:${address}` : ''
  const record =
    f.code === 'dmarc_missing'
      ? uri
        ? addRUA('v=DMARC1; p=none', uri)
        : 'v=DMARC1; p=none'
      : uri && f.fix_old
        ? addRUA(f.fix_old, uri)
        : undefined
  const host = address.slice(address.lastIndexOf('@') + 1)
  const org = f.params?.org_domain
  const external = !!record && !!uri && !!org && host !== org && !host.endsWith(`.${org}`)
  return { domain, record, host, authorization: external ? `${domain}._report._dmarc.${host}` : undefined }
}
