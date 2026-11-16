import clsx from 'clsx'
import { Menu, Search as SearchIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet } from 'react-router'

import { useOpenAlertCount } from '../lib/alerts'
import { useBrandColor } from '../lib/brand'
import { useMe, useOrg } from '../lib/hooks'
import { useOnNavigate } from '../lib/navigation'
import { openSearch } from '../lib/search'
import { CommandPalette } from './CommandPalette'
import { ImportDialog } from './ImportDialog'
import { SidebarContent, UserMenu } from './Sidebar'
import { Sheet, SheetContent, SheetTitle } from './ui/sheet'
import { CountBadge, ErrorBox, Spinner } from './ui'

const collapsedKey = 'rualens.sidebar-collapsed'

function storedCollapsed() {
  try {
    return localStorage.getItem(collapsedKey) === '1'
  } catch {
    return false
  }
}

/**
 * Layout is the app shell: a floating sidebar on desktop, collapsible to icons, and on phones a
 * top bar whose menu opens the sidebar as a drawer.
 */
export function Layout() {
  const { t } = useTranslation()
  const me = useMe()
  const { org } = useOrg()
  const [menuOpen, setMenuOpen] = useState(false)
  const [collapsed, setCollapsed] = useState(storedCollapsed)
  const openAlerts = useOpenAlertCount()
  useBrandColor(org?.brand_color)
  useOnNavigate(() => setMenuOpen(false))
  useEffect(() => {
    if (org) localStorage.setItem('rualens.org', org.id)
  }, [org])

  const toggle = () => {
    setCollapsed(!collapsed)
    try {
      localStorage.setItem(collapsedKey, collapsed ? '0' : '1')
    } catch {
      // The choice still applies to this page view.
    }
  }

  if (me.isPending) return <Spinner />
  if (me.error) return <div className="p-6"><ErrorBox error={me.error} /></div>
  if (!org) return <Navigate to="/" replace />

  return (
    <div
      className={clsx(
        'min-h-dvh px-[max(16px,env(safe-area-inset-left))] lg:grid lg:gap-7 lg:py-3',
        collapsed ? 'lg:grid-cols-[68px_minmax(0,1fr)]' : 'lg:grid-cols-[248px_minmax(0,1fr)]',
      )}
    >
      <aside className="sticky top-3 hidden h-[calc(100dvh-24px)] overflow-hidden rounded-lg bg-surface lg:block" aria-label={t('sidebar.label')}>
        <SidebarContent collapsed={collapsed} onToggle={toggle} />
      </aside>

      <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
        <SheetContent side="left" aria-describedby={undefined} className="rounded-r-lg">
          <SheetTitle className="sr-only">{t('sidebar.menu')}</SheetTitle>
          <SidebarContent />
        </SheetContent>
      </Sheet>

      <div className="min-w-0">
        <header className="sticky top-0 z-20 -mx-1 flex h-14 items-center gap-1 bg-bg lg:hidden">
          <button
            type="button"
            onClick={() => setMenuOpen(true)}
            aria-label={openAlerts.data ? t('sidebar.openMenuAlerts', { count: openAlerts.data }) : t('sidebar.openMenu')}
            className="relative grid size-11 place-items-center rounded-md text-ink-2 hover:bg-surface"
          >
            <Menu className="size-5" aria-hidden />
            {!!openAlerts.data && <CountBadge className="absolute top-1 right-0.5" count={openAlerts.data} />}
          </button>
          <span className="flex flex-1 items-center gap-2 text-[15px] font-semibold tracking-tight">
            <img src="/favicon.svg" alt="" className="size-6" />
            RuaLens
          </span>
          <button
            type="button"
            onClick={openSearch}
            aria-label={t('search.label')}
            className="grid size-11 place-items-center rounded-md text-ink-2 hover:bg-surface"
          >
            <SearchIcon className="size-5" aria-hidden />
          </button>
          <UserMenu compact />
        </header>
        <main className="mx-auto w-full max-w-[1680px] pt-2 pb-20 lg:pt-[18px]">
          <Outlet />
        </main>
      </div>
      <CommandPalette />
      <ImportDialog />
    </div>
  )
}
