import { msg } from './i18n'
import type { InstanceUpdate, UpdateSeverity } from './types'

/** The severity of an update: that of its security fixes, or none for a release without any. */
export type UpdateLevel = UpdateSeverity | 'none'

export const updateLevel = (s: UpdateSeverity | null | undefined): UpdateLevel => s ?? 'none'

/** The label of each level's chip. */
export const levelLabel = {
  critical: msg('update.severity.critical'),
  high: msg('update.severity.high'),
  medium: msg('update.severity.medium'),
  low: msg('update.severity.low'),
  unspecified: msg('update.severity.unspecified'),
  none: msg('update.severity.none'),
}

/** The colours of each level, from the status tokens: background and text of the chip and the notice. */
export const levelClass: Record<UpdateLevel, string> = {
  critical: 'bg-critical-soft text-critical-ink',
  high: 'bg-notice-soft text-notice-ink',
  medium: 'bg-warning-soft text-warning-ink',
  low: 'bg-info-soft text-info-ink',
  unspecified: 'bg-warning-soft text-warning-ink',
  none: 'bg-surface-2 text-ink-2',
}

/** dismissedKey holds the release whose regular notice was dismissed, so the next one shows again. */
const dismissedKey = 'rualens.update-dismissed'
/** snoozedKey holds the release whose security notice was hidden, and until when. */
const snoozedKey = 'rualens.update-snoozed'
/** A security notice comes back a day after it was hidden, until the instance is updated. */
export const snoozeFor = 24 * 60 * 60_000

/** noticeHidden tells whether the notice of an update was dismissed (regular) or hidden for now (security). */
export function noticeHidden(u: InstanceUpdate, now = Date.now()): boolean {
  const latest = u.latest?.version
  if (!latest) return true
  if (u.severity === null) return localStorage.getItem(dismissedKey) === latest
  try {
    const s = JSON.parse(localStorage.getItem(snoozedKey) ?? 'null') as { version: string; until: number } | null
    return !!s && s.version === latest && now < s.until
  } catch {
    return false
  }
}

/** hideNotice dismisses the notice of a regular update for good, and hides that of a security update for a day. */
export function hideNotice(u: InstanceUpdate, now = Date.now()) {
  const latest = u.latest?.version
  if (!latest) return
  if (u.severity === null) localStorage.setItem(dismissedKey, latest)
  else localStorage.setItem(snoozedKey, JSON.stringify({ version: latest, until: now + snoozeFor }))
}
