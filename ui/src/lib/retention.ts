import i18n from './i18n'
import type { RetentionSettings } from './types'

export type RetentionKey = keyof RetentionSettings

const presets = [30, 60, 90, 180, 365, 730, 1095, 1825, 3650]
const rawPresets = [7, 30, 90, 180, 365]

/** retentionOptions lists the choices for a setting, null meaning forever, with the current value when custom. */
export function retentionOptions(key: RetentionKey, current: number | null): (number | null)[] {
  const days = key === 'raw_days' ? rawPresets : presets
  const all = current == null || days.includes(current) ? days : [...days, current].sort((a, b) => a - b)
  return [null, ...all]
}

export function retentionLabel(days: number | null): string {
  if (days == null) return i18n.t('retention.forever')
  if (days % 365 === 0) return i18n.t('retention.years', { count: days / 365 })
  return i18n.t('retention.days', { count: days })
}

/** shortened returns the settings a draft makes stricter than the current ones, which delete data. */
export function shortened(current: RetentionSettings, draft: RetentionSettings): RetentionKey[] {
  return (Object.keys(draft) as RetentionKey[]).filter((k) => {
    const next = draft[k]
    const prev = current[k]
    return next != null && (prev == null || next < prev)
  })
}
