import { api } from './api'
import type { OAuthStartInput, OAuthStartResult, Source } from './types'

export const sourceKindLabels: Record<Source['kind'], string> = {
  imap: 'IMAP mailbox',
  msgraph: 'Microsoft 365',
  gmail: 'Gmail',
}

/**
 * startOAuth asks the API for the provider's authorization URL and leaves the
 * app for it. The provider sends the browser back to the Sources page with
 * oauth_connected or oauth_error in the query string.
 */
export async function startOAuth(base: string, kind: Source['kind'], input: OAuthStartInput): Promise<void> {
  const { authorization_url } = await api.post<OAuthStartResult>(`${base}/sources/oauth/${kind}`, input)
  window.location.assign(authorization_url)
  // Keep callers pending while the browser navigates away.
  await new Promise(() => {})
}
