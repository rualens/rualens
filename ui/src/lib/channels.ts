import { Mail, Webhook, type LucideIcon } from 'lucide-react'

import { serviceLogo } from './brands'

import i18n, { msg, type MessageKey } from './i18n'
import type { NotificationChannel } from './types'

export type ChannelKind = NotificationChannel['kind']

/** The kinds of channel, in the order the form offers them. */
export const channelKinds: ChannelKind[] = ['email', 'webhook', 'slack', 'teams', 'discord']

/** isChat tells the chat kinds, whose secret is the incoming webhook URL. */
export const isChat = (kind: ChannelKind): kind is 'slack' | 'teams' | 'discord' =>
  kind === 'slack' || kind === 'teams' || kind === 'discord'

const labels: Record<ChannelKind, MessageKey> = {
  email: msg('notif.email'),
  webhook: msg('notif.webhook'),
  slack: msg('notif.slack'),
  teams: msg('notif.teams'),
  discord: msg('notif.discord'),
}

const helps: Record<ChannelKind, MessageKey> = {
  email: msg('notif.emailHelp'),
  webhook: msg('notif.webhookHelp'),
  slack: msg('notif.slackHelp'),
  teams: msg('notif.teamsHelp'),
  discord: msg('notif.discordHelp'),
}

/** Where to find the incoming webhook URL of each chat kind. */
const urlHelps: Record<'slack' | 'teams' | 'discord', MessageKey> = {
  slack: msg('notif.slackUrl'),
  teams: msg('notif.teamsUrl'),
  discord: msg('notif.discordUrl'),
}

/** Placeholders showing the shape of each chat kind's URL. */
export const chatUrlPlaceholder: Record<'slack' | 'teams' | 'discord', string> = {
  slack: 'https://hooks.slack.com/services/…',
  teams: 'https://….logic.azure.com/workflows/…',
  discord: 'https://discord.com/api/webhooks/…',
}

export const channelKindLabel = (kind: ChannelKind) => i18n.t(labels[kind])
export const channelKindHelp = (kind: ChannelKind) => i18n.t(helps[kind])
export const chatUrlHelp = (kind: 'slack' | 'teams' | 'discord') => i18n.t(urlHelps[kind])

/** The icon of each kind of channel: a Lucide icon, or the URL of the service's logo. */
export const channelIcons: Record<ChannelKind, LucideIcon | string> = {
  email: Mail,
  webhook: Webhook,
  slack: serviceLogo('slack'),
  teams: serviceLogo('microsoft-teams'),
  discord: serviceLogo('discord'),
}
