import clsx from 'clsx'
import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Navigate, NavLink, Outlet } from 'react-router'

import { useOpenAlertCount } from '../lib/alerts'
import { useMe, useOrg } from '../lib/hooks'
import { nav, orgPath } from '../lib/nav'
import { Topbar } from './Topbar'
import { CountBadge, ErrorBox, Spinner } from './ui'

export function Layout() {
  const me = useMe()
  const { orgId, org, canAdmin } = useOrg()
  const [menuOpen, setMenuOpen] = useState(false)
  const openAlerts = useOpenAlertCount()
  useEffect(() => {
    if (org) localStorage.setItem('rualens.org', org.id)
  }, [org])

  if (me.isPending) return <Spinner />
  if (me.error) return <div className="p-6"><ErrorBox error={me.error} /></div>
  if (!org) return <Navigate to="/" replace />

  return (
    <div className="min-h-full">
      <aside
        className={clsx(
          'fixed inset-y-0 left-0 z-30 flex w-60 flex-col border-r border-line bg-surface transition-transform lg:translate-x-0',
          menuOpen ? 'translate-x-0' : '-translate-x-full',
        )}
      >
        <div className="flex h-14 shrink-0 items-center justify-between border-b border-line px-4">
          <Logo />
          <button className="rounded p-1 text-ink-3 lg:hidden" onClick={() => setMenuOpen(false)} aria-label="Close menu">
            <X className="size-5" />
          </button>
        </div>
        <nav className="flex-1 space-y-0.5 overflow-y-auto px-2 py-3" aria-label="Main">
          {nav
            .filter((n) => !n.admin || canAdmin)
            .map((n) => (
              <NavLink
                key={n.label}
                to={orgPath(orgId, n.to)}
                end={!n.to}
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
                {n.to === 'alerts' && !!openAlerts.data && (
                  <CountBadge className="ml-auto" count={openAlerts.data} label="open alerts" />
                )}
              </NavLink>
            ))}
        </nav>
      </aside>
      {menuOpen && <div className="fixed inset-0 z-[25] bg-black/30 lg:hidden" onClick={() => setMenuOpen(false)} />}

      <Topbar onOpenMenu={() => setMenuOpen(true)} />

      <div className="pt-14 lg:pl-60">
        <main className="mx-auto w-full max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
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
