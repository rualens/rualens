import type { Tone } from '../components/ui'
import i18n from './i18n'
import type { AuditEvent } from './types'

/** auditGroups are the target types of audit actions and their actions, in the order of the action filter. */
export const auditGroups: { type: string; actions: string[] }[] = [
  { type: 'org', actions: ['org.create', 'org.update', 'org.logo_update', 'org.logo_delete', 'org.delete'] },
  { type: 'settings', actions: ['settings.retention_update', 'settings.privacy_update'] },
  { type: 'member', actions: ['member.join', 'member.update', 'member.remove'] },
  { type: 'invitation', actions: ['invitation.create', 'invitation.resend', 'invitation.delete', 'invitation.decline'] },
  { type: 'group_mapping', actions: ['group_mapping.create', 'group_mapping.update', 'group_mapping.delete'] },
  { type: 'api_token', actions: ['api_token.create', 'api_token.revoke'] },
  { type: 'domain', actions: ['domain.create', 'domain.bulk_add', 'domain.delete'] },
  { type: 'dns_record', actions: ['dns_record.apply'] },
  { type: 'rollout', actions: ['rollout.apply'] },
  { type: 'dkim_selector', actions: ['dkim_selector.create', 'dkim_selector.delete'] },
  { type: 'dns_connection', actions: ['dns_connection.create', 'dns_connection.update', 'dns_connection.delete', 'dns_connection.check'] },
  { type: 'approved_sender', actions: ['approved_sender.create', 'approved_sender.delete'] },
  { type: 'source', actions: ['source.create', 'source.oauth_start', 'source.reconnect', 'source.update', 'source.delete', 'source.test', 'source.sync'] },
  { type: 'channel', actions: ['channel.create', 'channel.update', 'channel.delete', 'channel.test'] },
  { type: 'alert_rule', actions: ['alert_rule.update'] },
  { type: 'report', actions: ['report.upload'] },
]

/** instanceAuditGroups are the target types and actions of the instance's audit log. */
export const instanceAuditGroups: { type: string; actions: string[] }[] = [
  { type: 'instance_admin', actions: ['instance_admin.add', 'instance_admin.remove', 'instance_admin.security_emails'] },
  { type: 'instance_setting', actions: ['instance_setting.update', 'instance_setting.reset'] },
]

/** instanceSections names the sections of the Instance page, the targets of instance_setting actions. */
const instanceSections: Record<string, string> = {
  smtp: 'instance.smtp.title',
  organizations: 'instance.general.creation',
  registration: 'instance.general.registration',
  language: 'instance.general.language',
  retention: 'instance.general.retention',
  uploads: 'instance.general.uploads',
  google: 'instance.apps.google',
  microsoft: 'instance.apps.microsoft',
}

// Types and actions are snake_case, which the key types read as i18next contexts.
const tr = i18n.t as unknown as (key: string, params?: Record<string, unknown>) => string

/** auditGroupLabel names a target type; allOf names the filter of all its actions. */
export function auditGroupLabel(type: string, allOf = false): string {
  return tr(`audit.${allOf ? 'allOf' : 'group'}.${type}`)
}

export function auditActionLabel(action: string): string {
  return i18n.exists(`audit.action.${action}`) ? tr(`audit.action.${action}`) : action
}

/** auditActionTone marks what adds and what removes, with the icon Badge pairs with the color. */
export function auditActionTone(action: string): Tone {
  const verb = action.slice(action.indexOf('.') + 1)
  if (['delete', 'remove', 'revoke'].includes(verb)) return 'critical'
  if (['create', 'join', 'add'].includes(verb)) return 'good'
  return 'neutral'
}

/** auditTarget returns a readable name of the target when the request carried one, else its id. */
export function auditTarget(e: AuditEvent): string {
  const req = (e.details.request ?? {}) as Record<string, unknown>
  for (const k of ['name', 'email', 'group', 'ip_range', 'selector']) {
    if (typeof req[k] === 'string' && req[k]) return req[k] as string
  }
  // Removals name what they removed outside the request.
  if (typeof e.details.email === 'string' && e.details.email) return e.details.email
  if (e.action.startsWith('instance_setting.') && instanceSections[e.target_id]) return tr(instanceSections[e.target_id])
  if (e.action === 'domain.bulk_add' && Array.isArray(req.domains)) return i18n.t('audit.domains', { count: req.domains.length })
  // A policy step names the record it published.
  if (e.action === 'rollout.apply' && typeof req.record === 'string' && req.record) return req.record
  if (e.action === 'report.upload' && Array.isArray(e.details.files)) {
    const n = e.details.files.length
    return n === 1 ? String((e.details.files[0] as { file?: string }).file ?? i18n.t('audit.oneFile')) : i18n.t('audit.files', { count: n })
  }
  return e.target_id
}
