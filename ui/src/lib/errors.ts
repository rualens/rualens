import { ApiError } from './api'
import i18n from './i18n'

/**
 * errorMessage says what went wrong in the current language. The API's own messages, about the
 * request, are translated when the UI knows their key (see apiMessage) and shown as they come otherwise;
 * server and network failures get a translated sentence.
 */
export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === 'unauthorized' && error.status === 401) return i18n.t('errors.sessionExpired')
    if (error.code === 'config') return i18n.t('errors.config')
    if (error.status >= 500) return i18n.t('errors.server', { status: error.status })
    return error.message
  }
  if (error instanceof TypeError) return i18n.t('errors.network')
  return error instanceof Error ? error.message : String(error)
}
