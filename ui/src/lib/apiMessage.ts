import i18n from './i18n'

// Keys are snake_case, which the key types read as i18next contexts.
const tr = i18n.t as unknown as (key: string, params?: Record<string, unknown>) => string

/**
 * apiMessage translates a message of the API from its key and params, or returns the API's English message
 * when the key is unknown, as for a newer API. The field a message names, a raw name such as aggregate_days or
 * the English label of a DNS provider field, is translated too.
 */
export function apiMessage(key: string | undefined, params: Record<string, unknown> | undefined, message: string): string {
  if (!key || !i18n.exists(`apiError.${key}`)) return message
  const p: Record<string, unknown> = { ...params }
  if (typeof p.kind === 'string' && typeof p.key === 'string' && i18n.exists(`dnsField.${p.kind}.${p.key}.label`)) {
    p.field = tr(`dnsField.${p.kind}.${p.key}.label`)
  } else if (typeof p.field === 'string' && i18n.exists(`apiField.${p.field}`)) {
    p.field = tr(`apiField.${p.field}`)
  }
  return tr(`apiError.${key}`, p)
}
