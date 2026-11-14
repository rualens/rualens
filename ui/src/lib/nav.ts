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
  icon: LucideIcon
  /** Breadcrumb label for the detail page below this section, if any. */
  detail?: string
  admin?: boolean
}

export const nav: NavItem[] = [
  { to: '', label: 'Dashboard', icon: LayoutDashboard },
  { to: 'alerts', label: 'Alerts', icon: Bell },
  { to: 'reports', label: 'Aggregate reports', icon: ScrollText, detail: 'Report' },
  { to: 'forensic', label: 'Failure reports', icon: FileWarning, detail: 'Failure report' },
  { to: 'tls', label: 'TLS reports', icon: LockKeyhole, detail: 'TLS report' },
  { to: 'domains', label: 'Domains', icon: Globe },
  { to: 'senders', label: 'Senders', icon: Send },
  { to: 'sources', label: 'Sources', icon: Inbox },
  { to: 'upload', label: 'Upload', icon: Upload, admin: true },
  { to: 'settings', label: 'Settings', icon: Settings },
]

export const orgPath = (orgId: string, to: string) => `/o/${orgId}${to ? `/${to}` : ''}`

/** Languages the UI is translated into. */
export const languages = [{ code: 'en', label: 'English' }]
