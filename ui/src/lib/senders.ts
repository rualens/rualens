import type { Sender } from './types'

export const senderKindLabel: Record<Sender['kind'], string> = {
  provider: 'Known provider',
  domain: 'Reverse DNS domain',
  network: 'Network',
  ip: 'IP address',
}

/** senderFailing returns the messages of a sender that failed DMARC. */
export const senderFailing = (s: Sender) => s.messages - s.compliant
