import { msg, type MessageKey } from './i18n'
import type { Role } from './types'

/** The catalog keys of the role names. */
export const roleLabels: Record<Role, MessageKey> = {
  viewer: msg('roles.viewer'),
  admin: msg('roles.admin'),
  owner: msg('roles.owner'),
}
