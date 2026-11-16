import {
  Bell,
  FileWarning,
  Globe,
  Inbox,
  LayoutDashboard,
  LockKeyhole,
  ScrollText,
  Send,
  Settings,
  Upload,
  type LucideIcon,
} from 'lucide-react'

export interface NavItem {
  /** Path segment under /o/:orgId; empty for the dashboard. */
  to: string
  label: string
  /** Shorter label in the sidebar, where the group gives the context. */
  short?: string
  icon: LucideIcon
  /** Sidebar group; items without one sit at the top. */
  group?: 'Reports' | 'Inventory' | 'Setup'
  /** Reached through search only, not the sidebar. */
  searchOnly?: boolean
  admin?: boolean
}

export const nav: NavItem[] = [
  { to: '', label: 'Dashboard', icon: LayoutDashboard },
  { to: 'alerts', label: 'Alerts', icon: Bell },
  { to: 'reports', label: 'Aggregate reports', short: 'Aggregate', icon: ScrollText, group: 'Reports' },
  { to: 'forensic', label: 'Failure reports', short: 'Failure', icon: FileWarning, group: 'Reports' },
  { to: 'tls', label: 'TLS reports', short: 'TLS', icon: LockKeyhole, group: 'Reports' },
  { to: 'domains', label: 'Domains', icon: Globe, group: 'Inventory' },
  { to: 'senders', label: 'Senders', icon: Send, group: 'Inventory' },
  { to: 'sources', label: 'Sources', icon: Inbox, group: 'Setup' },
  { to: 'settings', label: 'Settings', icon: Settings, group: 'Setup' },
  { to: 'upload', label: 'Upload reports', icon: Upload, searchOnly: true, admin: true },
]

export const orgPath = (orgId: string, to: string) => `/o/${orgId}${to ? `/${to}` : ''}`

/** Languages the UI is translated into. */
export const languages = [{ code: 'en', label: 'English' }]

export const docsUrl = 'https://docs.rualens.app'
