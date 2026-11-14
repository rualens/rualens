import type { Tone } from '../components/ui'
import type { FailureClass, FailureClasses } from './types'

/** Failure classes, in the order they are shown. */
export const failureClasses: FailureClass[] = ['spoofing', 'misconfiguration', 'forwarding', 'unknown']

export const failureClassLabel: Record<FailureClass, string> = {
  misconfiguration: 'Misconfiguration',
  forwarding: 'Forwarding',
  spoofing: 'Spoofing',
  unknown: 'Unverified',
}

export const failureClassTone: Record<FailureClass, Tone> = {
  misconfiguration: 'warning',
  forwarding: 'info',
  spoofing: 'critical',
  unknown: 'neutral',
}

export const failureClassDescription: Record<FailureClass, string> = {
  misconfiguration: 'Your own senders, not yet aligned with your domain',
  forwarding: 'Forwarded and mailing list mail, usually harmless',
  spoofing: 'Unknown servers passing neither DKIM nor SPF',
  unknown: 'Servers authenticating for another domain',
}

/** failingTotal sums the failing messages of all classes. */
export const failingTotal = (f: FailureClasses) => failureClasses.reduce((n, c) => n + f[c], 0)

/** topFailureClass returns the class with most failing messages, if any. */
export function topFailureClass(f: FailureClasses): FailureClass | null {
  let top: FailureClass | null = null
  for (const c of failureClasses) if (f[c] > 0 && (!top || f[c] > f[top])) top = c
  return top
}
