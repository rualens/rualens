import { fmtDate, fmtRate } from './format'
import i18n from './i18n'
import type { DNSFinding } from './types'

/** fill formats the params of an API text that need the language: dates and rates. */
function fill(params: Record<string, string> = {}) {
  const out: Record<string, string> = { ...params }
  if (params.date) out.date = fmtDate(params.date)
  for (const k of ['rate', 'min_rate']) if (params[k]) out[k] = fmtRate(Number(params[k]) * 100, 1)
  return out
}

/**
 * apiText translates a text the API made, from its code and params, or returns the API's English message when the
 * catalog has no text for the code, as for results stored before codes existed.
 */
function apiText(group: 'findings' | 'rollout.blockers', m: { code?: string; params?: Record<string, string>; message: string }) {
  if (!m.code || !i18n.exists(`${group}.${m.code}`)) return m.message
  // Codes are snake_case, which the key types read as i18next contexts; no code ends in a plural suffix.
  const t = i18n.t as (key: string, params: Record<string, string>) => string
  return t(`${group}.${m.code}`, fill(m.params))
}

/** findingMessage is a DNS finding in the UI language, naming the SPF include or redirect it comes from. */
export function findingMessage(f: DNSFinding): string {
  if (!f.code || !i18n.exists(`findings.${f.code}`)) return f.message
  const text = apiText('findings', f)
  return f.term ? i18n.t('findings.fromTerm', { term: f.term, text }) : text
}

/** blockerMessage is a reason the next rollout step is not safe yet, in the UI language. */
export const blockerMessage = (b: { code: string; params?: Record<string, string>; message: string }) =>
  i18n.exists(`rollout.blockers.${b.code}`) ? apiText('rollout.blockers', b) : b.message

/** explanationText is the title or text of a sender explanation in the UI language, the API's English as fallback. */
export function explanationText(e: { code: string; params: Record<string, string>; title: string; text: string }, part: 'title' | 'text') {
  if (!i18n.exists(`explanations.${e.code}.${part}`)) return e[part]
  const t = i18n.t as (key: string, params: Record<string, string>) => string
  return t(`explanations.${e.code}.${part}`, e.params)
}
