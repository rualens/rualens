import type { Tone } from '../components/ui'
import i18n, { msg, type MessageKey } from './i18n'
import type { FailureClass, FailureClasses } from './types'

/** Failure classes, in the order they are shown. */
export const failureClasses: FailureClass[] = ['spoofing', 'misconfiguration', 'forwarding', 'unknown']

const labels: Record<FailureClass, MessageKey> = {
  misconfiguration: msg('failures.misconfiguration'),
  forwarding: msg('failures.forwarding'),
  spoofing: msg('failures.spoofing'),
  unknown: msg('failures.unknown'),
}

/** failureClassLabel names a failure class. */
export const failureClassLabel = (c: FailureClass) => i18n.t(labels[c])

/** The tone of each class, the same as the sender status it gives (senderStateTone). */
export const failureClassTone: Record<FailureClass, Tone> = {
  misconfiguration: 'warning',
  forwarding: 'info',
  spoofing: 'critical',
  unknown: 'warning',
}

const descriptions: Record<FailureClass, MessageKey> = {
  misconfiguration: msg('failures.misconfigurationHelp'),
  forwarding: msg('failures.forwardingHelp'),
  spoofing: msg('failures.spoofingHelp'),
  unknown: msg('failures.unknownHelp'),
}

/** failureClassDescription says what a failure class means. */
export const failureClassDescription = (c: FailureClass) => i18n.t(descriptions[c])

/** failingTotal sums the failing messages of all classes. */
export const failingTotal = (f: FailureClasses) => failureClasses.reduce((n, c) => n + f[c], 0)

/** topFailureClass returns the class with most failing messages, if any. */
export function topFailureClass(f: FailureClasses): FailureClass | null {
  let top: FailureClass | null = null
  for (const c of failureClasses) if (f[c] > 0 && (!top || f[c] > f[top])) top = c
  return top
}
