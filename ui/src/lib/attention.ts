import { fmtPercent, ratio } from './format'
import i18n from './i18n'
import type { StatsSummary } from './types'

/** Days without reports after which a domain is flagged: receivers report daily. */
export const staleDays = 7

/** A note that explains the figures of the period, shown under the open alerts. */
export interface FigureNote {
  key: string
  title: string
  description: string
}

/** figureNotes explains figures that look wrong but are expected, such as low SPF alignment. */
export function figureNotes(s: StatsSummary): FigureNote[] {
  const notes: FigureNote[] = []
  if (s.messages > 0 && ratio(s.compliant, s.messages) >= 0.9 && ratio(s.spf_aligned, s.messages) < 0.5) {
    notes.push({
      key: 'spf-note',
      title: i18n.t('attention.spfNote'),
      description: i18n.t('attention.spfNoteHelp', { rate: fmtPercent(s.compliant, s.messages) }),
    })
  }
  return notes
}
