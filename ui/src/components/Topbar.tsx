import { Bell, Building2, ChevronDown, ChevronRight, ChevronsUpDown, Languages, LogOut, Menu, Monitor, Moon, Plus, Sun } from 'lucide-react'
import { useAuth } from 'react-oidc-context'
import { Link, useLocation, useNavigate } from 'react-router'

import { useOpenAlertCount } from '../lib/alerts'
import { useMe, useOrg } from '../lib/hooks'
import { languages, nav, orgPath } from '../lib/nav'
import { setThemePref, useThemePref, type ThemePref } from '../lib/theme'
import { Search } from './Search'
import { CountBadge, Dropdown, MenuItem, MenuLabel, MenuSeparator } from './ui'

/** Topbar holds the org breadcrumb, the search box and the user menu. */
export function Topbar({ onOpenMenu }: { onOpenMenu: () => void }) {
  return (
    <header className="fixed inset-x-0 top-0 z-20 flex h-14 items-center gap-2 border-b border-line bg-surface px-3 sm:px-4 md:grid md:grid-cols-[1fr_minmax(0,28rem)_1fr] md:gap-4 lg:left-60">
      <div className="flex min-w-0 flex-1 items-center gap-1">
        <button className="rounded p-1 text-ink-2 hover:bg-surface-2 lg:hidden" onClick={onOpenMenu} aria-label="Open menu">
          <Menu className="size-5" />
        </button>
        <Breadcrumb />
      </div>
      <Search />
      <div className="flex items-center justify-end gap-1">
        <AlertsButton />
        <UserMenu />
      </div>
    </header>
  )
}

function Breadcrumb() {
  const { orgId } = useOrg()
  const { pathname } = useLocation()
  const [section = '', detail] = pathname.split('/').slice(3)
  const item = nav.find((n) => n.to === section)
  return (
    <nav aria-label="Breadcrumb" className="min-w-0">
      <ol className="flex min-w-0 items-center gap-1 text-sm">
        <li className="min-w-0">
          <OrgSwitcher section={section} />
        </li>
        {item && (
          <li className="hidden min-w-0 items-center gap-1 sm:flex">
            <ChevronRight className="size-4 shrink-0 text-ink-3" aria-hidden />
            {detail ? (
              <Link to={orgPath(orgId, item.to)} className="truncate text-ink-2 hover:text-ink">
                {item.label}
              </Link>
            ) : (
              <span aria-current="page" className="truncate font-medium">
                {item.label}
              </span>
            )}
          </li>
        )}
        {item?.detail && detail && (
          <li className="hidden min-w-0 items-center gap-1 sm:flex">
            <ChevronRight className="size-4 shrink-0 text-ink-3" aria-hidden />
            <span aria-current="page" className="truncate font-medium">
              {item.detail}
            </span>
          </li>
        )}
      </ol>
    </nav>
  )
}

/** OrgSwitcher switches organization, staying on the same section. */
function OrgSwitcher({ section }: { section: string }) {
  const me = useMe()
  const { org } = useOrg()
  const navigate = useNavigate()
  const orgs = me.data?.orgs ?? []
  return (
    <Dropdown
      label={`Organization: ${org?.name ?? ''}`}
      triggerClassName="h-8 px-2 font-medium text-ink hover:bg-surface-2"
      trigger={
        <>
          <Building2 className="size-4 shrink-0 text-ink-3" aria-hidden />
          <span className="truncate">{org?.name}</span>
          <ChevronsUpDown className="size-3.5 shrink-0 text-ink-3" aria-hidden />
        </>
      }
    >
      {(close) => (
        <>
          <MenuLabel>Organizations</MenuLabel>
          {orgs.map((o) => (
            <MenuItem
              key={o.id}
              selected={o.id === org?.id}
              onClick={() => {
                close()
                navigate(orgPath(o.id, nav.some((n) => n.to === section) ? section : ''))
              }}
            >
              {o.name}
              <span className="ml-1.5 text-xs text-ink-3 capitalize">{o.role}</span>
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem
            icon={<Plus className="size-4" aria-hidden />}
            onClick={() => {
              close()
              navigate('/welcome')
            }}
          >
            Other organizations…
          </MenuItem>
        </>
      )}
    </Dropdown>
  )
}

/** AlertsButton links to the alerts page and shows how many are open. */
function AlertsButton() {
  const { orgId } = useOrg()
  const open = useOpenAlertCount()
  const count = open.data ?? 0
  return (
    <Link
      to={`${orgPath(orgId, 'alerts')}?state=open`}
      className="relative grid size-9 place-items-center rounded-md text-ink-2 hover:bg-surface-2 hover:text-ink"
      aria-label={count ? `Alerts: ${count} open` : 'Alerts'}
      title={count ? `${count} open alerts` : 'Alerts'}
    >
      <Bell className="size-5" aria-hidden />
      {count > 0 && <CountBadge className="absolute -top-0.5 -right-0.5" count={count} />}
    </Link>
  )
}

const themes: { value: ThemePref; label: string; icon: typeof Sun }[] = [
  { value: 'system', label: 'System', icon: Monitor },
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
]

function UserMenu() {
  const auth = useAuth()
  const me = useMe()
  const theme = useThemePref()
  const user = me.data?.user
  const name = user?.name || user?.email || ''
  return (
    <Dropdown
      label="Account"
      align="end"
      triggerClassName="h-9 pl-1 pr-1.5 hover:bg-surface-2"
      trigger={
        <>
          <span className="grid size-7 shrink-0 place-items-center rounded-full bg-accent text-xs font-semibold text-accent-ink" aria-hidden>
            {initials(name)}
          </span>
          <span className="hidden max-w-40 truncate font-medium text-ink lg:block">{name}</span>
          <ChevronDown className="hidden size-3.5 text-ink-3 sm:block" aria-hidden />
        </>
      }
    >
      {() => (
        <>
          <div className="border-b border-line px-3 pt-2 pb-2.5">
            <p className="truncate text-sm font-medium">{name}</p>
            {user?.name && <p className="truncate text-xs text-ink-3">{user.email}</p>}
          </div>
          <MenuLabel>Theme</MenuLabel>
          {themes.map((t) => (
            <MenuItem key={t.value} icon={<t.icon className="size-4" aria-hidden />} selected={theme === t.value} onClick={() => setThemePref(t.value)}>
              {t.label}
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuLabel>Language</MenuLabel>
          {languages.map((l) => (
            <MenuItem key={l.code} icon={<Languages className="size-4" aria-hidden />} selected onClick={() => {}}>
              {l.label}
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem icon={<LogOut className="size-4" aria-hidden />} onClick={() => void auth.signoutRedirect()}>
            Sign out
          </MenuItem>
        </>
      )}
    </Dropdown>
  )
}

function initials(name: string) {
  const parts = name.split(/[\s@.]+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[1][0] : '')).toUpperCase() || '?'
}
