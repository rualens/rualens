import {
  Bell,
  FileWarning,
  Globe,
  Inbox,
  LayoutDashboard,
  LockKeyhole,
  Network,
  ScrollText,
  Send,
  ServerCog,
  Settings,
  type LucideIcon,
} from 'lucide-react'

import { msg, type MessageKey } from './i18n'

export interface NavItem {
  /** Path segment under /o/:orgId; empty for the dashboard. */
  to: string
  /** The catalog key of its name. */
  label: MessageKey
  /** Shorter name in the sidebar, where the group gives the context. */
  short?: MessageKey
  icon: LucideIcon
  /** Sidebar group; items without one sit at the top. */
  group?: NavGroup
  /** Uses the global period and domain filters, so links to it carry them. */
  filtered?: boolean
  /** Shown to organization admins and owners only. */
  admin?: boolean
  /** Shown to instance administrators only. */
  instanceAdmin?: boolean
}

export type NavGroup = 'reports' | 'inventory' | 'setup'

/** The sidebar groups, in order, with the catalog keys of their headings. */
export const navGroups: { key: NavGroup; label: MessageKey }[] = [
  { key: 'reports', label: msg('nav.group.reports') },
  { key: 'inventory', label: msg('nav.group.inventory') },
  { key: 'setup', label: msg('nav.group.setup') },
]

export const nav: NavItem[] = [
  { to: '', filtered: true, label: msg('nav.dashboard'), icon: LayoutDashboard },
  { to: 'alerts', label: msg('nav.alerts'), icon: Bell },
  { to: 'reports', filtered: true, label: msg('nav.aggregate'), short: msg('nav.aggregateShort'), icon: ScrollText, group: 'reports' },
  { to: 'forensic', filtered: true, label: msg('nav.failure'), short: msg('nav.failureShort'), icon: FileWarning, group: 'reports' },
  { to: 'tls', filtered: true, label: msg('nav.tls'), short: msg('nav.tlsShort'), icon: LockKeyhole, group: 'reports' },
  { to: 'domains', label: msg('nav.domains'), icon: Globe, group: 'inventory' },
  { to: 'senders', filtered: true, label: msg('nav.senders'), icon: Send, group: 'inventory' },
  { to: 'sources', label: msg('nav.sources'), icon: Inbox, group: 'setup' },
  { to: 'dns', label: msg('nav.dnsProviders'), icon: Network, group: 'setup' },
  { to: 'settings', label: msg('nav.settings'), icon: Settings, group: 'setup' },
  { to: 'instance', label: msg('nav.instance'), icon: ServerCog, group: 'setup', instanceAdmin: true },
]

/** navVisible reports whether a user with these rights sees a navigation item. */
export const navVisible = (n: NavItem, rights: { canAdmin: boolean; instanceAdmin: boolean }) =>
  (!n.admin || rights.canAdmin) && (!n.instanceAdmin || rights.instanceAdmin)

export const orgPath = (orgId: string, to: string) => `/o/${orgId}${to ? `/${to}` : ''}`

export const docsUrl = 'https://docs.rualens.app'

/** docsPage returns the address of a page of the documentation site, such as '/api/tokens/'. */
export const docsPage = (path: string) => docsUrl + path
