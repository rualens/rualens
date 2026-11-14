import type { Tone } from '../components/ui'
import type { AuditEvent } from './types'

/** auditGroups names the target types of audit actions and their actions, for labels and the action filter. */
export const auditGroups: { type: string; label: string; actions: Record<string, string> }[] = [
  {
    type: 'org',
    label: 'Organization',
    actions: { 'org.create': 'Organization created', 'org.update': 'Organization renamed', 'org.delete': 'Organization deleted' },
  },
  {
    type: 'settings',
    label: 'Settings',
    actions: { 'settings.retention_update': 'Data retention changed', 'settings.privacy_update': 'Privacy changed' },
  },
  {
    type: 'member',
    label: 'Members',
    actions: { 'member.join': 'Member joined', 'member.update': 'Member role changed', 'member.remove': 'Member removed' },
  },
  {
    type: 'invitation',
    label: 'Invitations',
    actions: {
      'invitation.create': 'Invitation sent',
      'invitation.resend': 'Invitation resent',
      'invitation.delete': 'Invitation deleted',
      'invitation.decline': 'Invitation declined',
    },
  },
  {
    type: 'group_mapping',
    label: 'Group mappings',
    actions: {
      'group_mapping.create': 'Group mapping created',
      'group_mapping.update': 'Group mapping changed',
      'group_mapping.delete': 'Group mapping deleted',
    },
  },
  {
    type: 'api_token',
    label: 'API tokens',
    actions: { 'api_token.create': 'API token created', 'api_token.revoke': 'API token revoked' },
  },
  {
    type: 'domain',
    label: 'Domains',
    actions: { 'domain.create': 'Domain added', 'domain.delete': 'Domain deleted' },
  },
  {
    type: 'dkim_selector',
    label: 'DKIM selectors',
    actions: { 'dkim_selector.create': 'DKIM selector added', 'dkim_selector.delete': 'DKIM selector removed' },
  },
  {
    type: 'approved_sender',
    label: 'Approved senders',
    actions: { 'approved_sender.create': 'Sender approved', 'approved_sender.delete': 'Sender approval removed' },
  },
  {
    type: 'source',
    label: 'Sources',
    actions: {
      'source.create': 'Source added',
      'source.oauth_start': 'Source connection started',
      'source.reconnect': 'Source reconnected',
      'source.update': 'Source changed',
      'source.delete': 'Source deleted',
      'source.test': 'Source tested',
      'source.sync': 'Source synced',
    },
  },
  {
    type: 'channel',
    label: 'Notification channels',
    actions: {
      'channel.create': 'Channel added',
      'channel.update': 'Channel changed',
      'channel.delete': 'Channel deleted',
      'channel.test': 'Channel tested',
    },
  },
  { type: 'alert_rule', label: 'Alert rules', actions: { 'alert_rule.update': 'Alert rule changed' } },
  { type: 'report', label: 'Reports', actions: { 'report.upload': 'Reports uploaded' } },
]

const labels = Object.fromEntries(auditGroups.flatMap((g) => Object.entries(g.actions)))

export function auditActionLabel(action: string): string {
  return labels[action] ?? action
}

/** auditActionTone marks what adds and what removes, with the icon Badge pairs with the color. */
export function auditActionTone(action: string): Tone {
  const verb = action.slice(action.indexOf('.') + 1)
  if (['delete', 'remove', 'revoke'].includes(verb)) return 'critical'
  if (['create', 'join'].includes(verb)) return 'good'
  return 'neutral'
}

/** auditTarget returns a readable name of the target when the request carried one, else its id. */
export function auditTarget(e: AuditEvent): string {
  const req = (e.details.request ?? {}) as Record<string, unknown>
  for (const k of ['name', 'email', 'group', 'ip_range', 'selector']) {
    if (typeof req[k] === 'string' && req[k]) return req[k] as string
  }
  if (e.action === 'report.upload' && Array.isArray(e.details.files)) {
    const n = e.details.files.length
    return n === 1 ? String((e.details.files[0] as { file?: string }).file ?? '1 file') : `${n} files`
  }
  return e.target_id
}
