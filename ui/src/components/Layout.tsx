import clsx from 'clsx'
import {
  FileWarning,
  Globe,
  Inbox,
  LayoutDashboard,
  LogOut,
  Menu,
  ScrollText,
  Settings,
  Upload,
  X,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useAuth } from 'react-oidc-context'
import { Navigate, NavLink, Outlet, useNavigate } from 'react-router'

import { useMe, useOrg } from '../lib/hooks'
import { ErrorBox, Spinner } from './ui'

const nav = [
  { to: '', label: 'Dashboard', icon: LayoutDashboard, end: true },
  { to: 'reports', label: 'Aggregate reports', icon: ScrollText },
  { to: 'forensic', label: 'Failure reports', icon: FileWarning },
  { to: 'domains', label: 'Domains', icon: Globe },
  { to: 'sources', label: 'Sources', icon: Inbox },
  { to: 'upload', label: 'Upload', icon: Upload, admin: true },
  { to: 'settings', label: 'Settings', icon: Settings },
]

export function Layout() {
  const me = useMe()
  const { orgId, org, canAdmin } = useOrg()
  const [menuOpen, setMenuOpen] = useState(false)
  useEffect(() => {
    if (org) localStorage.setItem('rualens.org', org.id)
  }, [org])

  if (me.isPending) return <Spinner />
  if (me.error) return <div className="p-6"><ErrorBox error={me.error} /></div>
  if (!org) return <Navigate to="/" replace />

  return (
    <div className="flex min-h-full">
      <aside
        className={clsx(
          'fixed inset-y-0 left-0 z-30 flex w-60 flex-col border-r border-line bg-surface transition-transform lg:static lg:translate-x-0',
          menuOpen ? 'translate-x-0' : '-translate-x-full',
        )}
      >
        <div className="flex h-14 items-center justify-between px-4">
          <Logo />
          <button className="rounded p-1 text-ink-3 lg:hidden" onClick={() => setMenuOpen(false)} aria-label="Close menu">
            <X className="size-5" />
          </button>
        </div>
        <OrgSwitcher />
        <nav className="flex-1 space-y-0.5 px-2 py-3" aria-label="Main">
          {nav
            .filter((n) => !n.admin || canAdmin)
            .map((n) => (
              <NavLink
                key={n.label}
                to={`/o/${orgId}${n.to ? `/${n.to}` : ''}`}
                end={n.end}
                onClick={() => setMenuOpen(false)}
                className={({ isActive }) =>
                  clsx(
                    'flex items-center gap-2.5 rounded-md px-2.5 py-2 text-sm',
                    isActive ? 'bg-surface-2 font-medium text-ink' : 'text-ink-2 hover:bg-surface-2 hover:text-ink',
                  )
                }
              >
                <n.icon className="size-4" aria-hidden />
                {n.label}
              </NavLink>
            ))}
        </nav>
        <UserBox />
      </aside>
      {menuOpen && <div className="fixed inset-0 z-20 bg-black/30 lg:hidden" onClick={() => setMenuOpen(false)} />}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center gap-3 border-b border-line bg-surface px-4 lg:hidden">
          <button className="rounded p-1 text-ink-2" onClick={() => setMenuOpen(true)} aria-label="Open menu">
            <Menu className="size-5" />
          </button>
          <Logo />
        </header>
        <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 sm:px-6 lg:px-8">
          <Outlet />
        </main>
      </div>
    </div>
  )
}

function Logo() {
  return (
    <span className="flex items-center gap-2 text-[15px] font-semibold tracking-tight">
      <img src="/favicon.svg" alt="" className="size-6" />
      RuaLens
    </span>
  )
}

function OrgSwitcher() {
  const me = useMe()
  const { orgId } = useOrg()
  const navigate = useNavigate()
  const orgs = me.data?.orgs ?? []
  return (
    <div className="px-3">
      <label className="sr-only" htmlFor="org-switcher">
        Organization
      </label>
      <select
        id="org-switcher"
        value={orgId}
        onChange={(e) => (e.target.value === '__new' ? navigate('/welcome') : navigate(`/o/${e.target.value}`))}
        className="h-9 w-full rounded-md border border-line bg-surface-2 px-2 text-sm font-medium text-ink focus:border-accent focus:outline-none"
      >
        {orgs.map((o) => (
          <option key={o.id} value={o.id}>
            {o.name}
          </option>
        ))}
        <option value="__new">Other organizations…</option>
      </select>
    </div>
  )
}

function UserBox() {
  const auth = useAuth()
  const me = useMe()
  const user = me.data?.user
  return (
    <div className="flex items-center gap-2 border-t border-line px-3 py-3">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{user?.name || user?.email}</p>
        {user?.name && <p className="truncate text-xs text-ink-3">{user.email}</p>}
      </div>
      <button
        onClick={() => void auth.signoutRedirect()}
        className="rounded p-1.5 text-ink-3 hover:bg-surface-2 hover:text-ink"
        aria-label="Sign out"
        title="Sign out"
      >
        <LogOut className="size-4" />
      </button>
    </div>
  )
}
