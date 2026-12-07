import clsx from 'clsx'
import {
  BookOpen,
  Building2,
  ChevronsUpDown,
  Languages,
  LogOut,
  Monitor,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search as SearchIcon,
  Sun,
} from 'lucide-react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAuth } from 'react-oidc-context'
import { NavLink, useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'

import { useOpenAlertCount } from '../lib/alerts'
import { useOrgLogo } from '../lib/brand'
import { api } from '../lib/api'
import { globalFilterParams } from '../lib/filters'
import { useConfig, useDomains, useMe, useOrg } from '../lib/hooks'
import { browserLanguage, languages, msg, setLanguage, type Language, type MessageKey } from '../lib/i18n'
import { docsUrl, nav, navGroups, navVisible, orgPath } from '../lib/nav'
import { roleLabels } from '../lib/roles'
import { openSearch } from '../lib/search'
import { setThemePref, useThemePref, type ThemePref } from '../lib/theme'
import type { Me, MeUpdate, OrgSummary } from '../lib/types'
import { InstanceAttention } from './InstanceAttention'
import { Logo } from './Logo'
import { CountBadge, Dropdown, MenuItem, MenuLabel, MenuSeparator } from './ui'

const groups = [undefined, ...navGroups]
const isMac = /Mac|iPhone|iPad/.test(navigator.userAgent)

/**
 * SidebarContent is the navigation: organization switcher and search at the top, grouped pages,
 * and documentation and the user menu at the bottom. Collapsed, it shows icons only.
 */
export function SidebarContent({ collapsed = false, onToggle }: { collapsed?: boolean; onToggle?: () => void }) {
  const { t } = useTranslation()
  const { orgId, canAdmin } = useOrg()
  const me = useMe()
  const openAlerts = useOpenAlertCount()
  const { search } = useLocation()
  // The period and domain filters follow the user from page to page.
  const carried = new URLSearchParams()
  new URLSearchParams(search).forEach((v, k) => globalFilterParams.includes(k) && carried.append(k, v))
  const keep = carried.size ? `?${carried}` : ''
  const label = (text: string) => !collapsed && <span className="min-w-0 flex-1 truncate">{text}</span>
  const item = clsx(
    'relative flex h-8.5 items-center gap-2.5 rounded-md text-[13.5px] whitespace-nowrap text-ink-2 hover:bg-surface-2 hover:text-ink pointer-coarse:h-11',
    collapsed ? 'justify-center' : 'px-2.5',
  )
  return (
    <div className="flex h-full flex-col gap-2.5 px-2.5 py-3.5">
      <div className={clsx('flex items-center justify-between gap-2 px-1.5', collapsed && 'flex-col')}>
        <Logo wordmark={!collapsed} />
        {onToggle && (
          <button
            type="button"
            onClick={onToggle}
            aria-label={collapsed ? t('sidebar.expand') : t('sidebar.collapse')}
            title={collapsed ? t('sidebar.expand') : t('sidebar.collapse')}
            className="grid size-7.5 place-items-center rounded-md text-ink-3 hover:bg-surface-2 hover:text-ink"
          >
            {collapsed ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}
          </button>
        )}
      </div>
      <OrgSwitcher collapsed={collapsed} />
      <button
        type="button"
        onClick={openSearch}
        title={t('search.label')}
        className={clsx(
          'flex h-8.5 shrink-0 items-center gap-2 rounded-md bg-surface-2 text-[13px] text-ink-3 hover:text-ink-2 pointer-coarse:h-11',
          collapsed ? 'justify-center' : 'px-2.5',
        )}
      >
        <SearchIcon className="size-4 shrink-0" aria-hidden />
        {collapsed ? (
          <span className="sr-only">{t('search.label')}</span>
        ) : (
          <>
            <span className="flex-1 text-left">{t('search.placeholder')}</span>
            <kbd className="rounded border border-line-strong bg-surface px-1.5 font-mono text-[11px]">{isMac ? '⌘K' : 'Ctrl K'}</kbd>
          </>
        )}
      </button>
      <nav className="-mx-1 flex flex-1 flex-col gap-3.5 overflow-y-auto px-1 pt-1" aria-label={t('sidebar.main')}>
        {groups.map((g) => (
          <div key={g?.key ?? 'top'} className="flex flex-col gap-px">
            {g && !collapsed && (
              <div className="px-2.5 pb-1.5 text-[11px] font-medium tracking-[0.06em] text-ink-3 uppercase">{t(g.label)}</div>
            )}
            {nav
              .filter((n) => n.group === g?.key && navVisible(n, { canAdmin, instanceAdmin: !!me.data?.instance_admin }))
              .map((n) => (
                <NavLink
                  key={n.to}
                  to={`${orgPath(orgId, n.to)}${n.filtered ? keep : ''}`}
                  end={!n.to}
                  title={collapsed ? t(n.label) : undefined}
                  className={({ isActive }) => clsx(item, isActive && 'bg-surface-2 font-medium text-ink')}
                >
                  <n.icon className="size-4 shrink-0" aria-hidden />
                  {collapsed && <span className="sr-only">{t(n.label)}</span>}
                  {label(t(n.short ?? n.label))}
                  {n.to === 'alerts' && !!openAlerts.data && (
                    <CountBadge
                      className={clsx(collapsed && 'absolute top-0.5 right-0.5')}
                      count={openAlerts.data}
                      label={t('alerts.openCount', { count: openAlerts.data })}
                    />
                  )}
                  {n.to === 'instance' && <InstanceAttention className={clsx(collapsed && 'absolute top-0.5 right-0.5')} />}
                </NavLink>
              ))}
          </div>
        ))}
      </nav>
      <div className="flex flex-col gap-0.5 border-t border-line pt-2.5">
        <a href={docsUrl} target="_blank" rel="noreferrer noopener" title={collapsed ? t('sidebar.docs') : undefined} className={item}>
          <BookOpen className="size-4 shrink-0" aria-hidden />
          {collapsed && <span className="sr-only">{t('sidebar.docs')}</span>}
          {label(t('sidebar.docs'))}
        </a>
        <UserMenu collapsed={collapsed} />
      </div>
    </div>
  )
}

/** OrgAvatar shows the organization's logo, or its initials. */
export function OrgAvatar({ org, className }: { org?: Pick<OrgSummary, 'name' | 'logo_url'>; className?: string }) {
  const logo = useOrgLogo(org)
  if (logo) {
    return <img src={logo} alt="" className={clsx('size-7 shrink-0 rounded-md border border-line bg-white object-contain p-0.5', className)} />
  }
  const name = org?.name ?? ''
  return (
    <span
      className={clsx(
        'grid size-7 shrink-0 place-items-center rounded-md border border-line bg-surface-2 text-[11px] font-semibold text-ink-2',
        className,
      )}
      aria-hidden
    >
      {initials(name)}
    </span>
  )
}

/** OrgSwitcher switches organization, staying on the same section. */
function OrgSwitcher({ collapsed }: { collapsed: boolean }) {
  const { t } = useTranslation()
  const me = useMe()
  const { org } = useOrg()
  const domains = useDomains()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const section = pathname.split('/')[3] ?? ''
  const orgs = me.data?.orgs ?? []
  const count = domains.data?.length
  return (
    <Dropdown
      label={t('orgSwitcher.label', { name: org?.name ?? '' })}
      triggerClassName={clsx(
        'w-full shrink-0 rounded-lg text-left hover:bg-surface-2',
        collapsed ? 'justify-center py-1.5' : 'gap-2.5 border border-line p-2',
      )}
      trigger={
        <>
          <OrgAvatar org={org} />
          {!collapsed && (
            <>
              <span className="min-w-0 flex-1 leading-tight">
                <span className="block truncate text-[13px] font-medium text-ink">{org?.name}</span>
                <span className="block truncate text-xs text-ink-3">
                  {org && t(roleLabels[org.role])}
                  {count !== undefined && ` · ${t('orgSwitcher.domains', { count })}`}
                </span>
              </span>
              <ChevronsUpDown className="size-3.5 shrink-0 text-ink-3" aria-hidden />
            </>
          )}
        </>
      }
    >
      {() => (
        <>
          <MenuLabel>{t('orgSwitcher.organizations')}</MenuLabel>
          {orgs.map((o) => (
            <MenuItem
              key={o.id}
              icon={<Building2 aria-hidden />}
              selected={o.id === org?.id}
              onClick={() => void navigate(orgPath(o.id, nav.some((n) => n.to === section) ? section : ''))}
            >
              {o.name}
              <span className="ml-1.5 text-xs text-ink-3">{t(roleLabels[o.role])}</span>
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem icon={<Plus aria-hidden />} onClick={() => void navigate('/welcome')}>
            {t('orgSwitcher.other')}
          </MenuItem>
        </>
      )}
    </Dropdown>
  )
}

const themes: { value: ThemePref; label: MessageKey; icon: typeof Sun }[] = [
  { value: 'system', label: msg('theme.system'), icon: Monitor },
  { value: 'light', label: msg('theme.light'), icon: Sun },
  { value: 'dark', label: msg('theme.dark'), icon: Moon },
]

/** useSetLanguage switches the UI to a language and saves it as the user's choice; null follows the browser. */
function useSetLanguage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  return async (code: Language | null) => {
    await setLanguage(code ?? browserLanguage())
    try {
      const user = await api.patch<Me['user']>('/me', { locale: code } satisfies MeUpdate)
      qc.setQueryData<Me>(['me'], (me) => me && { ...me, user: { ...me.user, locale: user.locale } })
    } catch {
      toast.error(t('language.saveFailed'))
    }
  }
}

/** UserMenu holds theme, language and sign out. In the phone top bar it shows the avatar only. */
export function UserMenu({ collapsed = false, compact = false }: { collapsed?: boolean; compact?: boolean }) {
  const { t } = useTranslation()
  const auth = useAuth()
  const changeLanguage = useSetLanguage()
  const me = useMe()
  const theme = useThemePref()
  const { version } = useConfig()
  const user = me.data?.user
  const name = user?.name || user?.email || ''
  const avatar = (
    <span className="grid size-7.5 shrink-0 place-items-center rounded-full bg-accent text-[11px] font-semibold text-accent-ink" aria-hidden>
      {initials(name)}
    </span>
  )
  return (
    <Dropdown
      label={t('userMenu.label')}
      align={compact ? 'end' : 'start'}
      side={compact ? 'bottom' : 'top'}
      triggerClassName={clsx(
        'rounded-lg text-left',
        compact ? 'size-11 justify-center' : 'w-full gap-2.5 p-1.5 hover:bg-surface-2',
        collapsed && 'justify-center',
      )}
      trigger={
        compact || collapsed ? (
          avatar
        ) : (
          <>
            {avatar}
            <span className="min-w-0 flex-1 leading-tight">
              <span className="block truncate text-[13px] font-medium text-ink">{name}</span>
              {user?.name && <span className="block truncate text-xs text-ink-3">{user.email}</span>}
            </span>
            <ChevronsUpDown className="size-3.5 shrink-0 text-ink-3" aria-hidden />
          </>
        )
      }
    >
      {() => (
        <>
          {(compact || collapsed) && (
            <>
              <div className="px-2.5 pt-1.5 pb-2">
                <p className="truncate text-sm font-medium">{name}</p>
                {user?.name && <p className="truncate text-xs text-ink-3">{user.email}</p>}
              </div>
              <MenuSeparator />
            </>
          )}
          <MenuLabel>{t('userMenu.theme')}</MenuLabel>
          {themes.map((th) => (
            <MenuItem key={th.value} icon={<th.icon aria-hidden />} selected={theme === th.value} onClick={() => setThemePref(th.value)}>
              {t(th.label)}
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuLabel>{t('userMenu.language')}</MenuLabel>
          <MenuItem icon={<Monitor aria-hidden />} selected={!user?.locale} onClick={() => void changeLanguage(null)}>
            {t('language.browser')}
          </MenuItem>
          {languages.map((l) => (
            <MenuItem key={l.code} icon={<Languages aria-hidden />} selected={user?.locale === l.code} onClick={() => void changeLanguage(l.code)}>
              <span lang={l.code}>{l.name}</span>
            </MenuItem>
          ))}
          <MenuSeparator />
          <MenuItem icon={<LogOut aria-hidden />} onClick={() => void auth.signoutRedirect()}>
            {t('userMenu.signOut')}
          </MenuItem>
          <MenuSeparator />
          <p className="px-2.5 py-1.5 text-xs text-ink-3">{t('userMenu.version', { version })}</p>
        </>
      )}
    </Dropdown>
  )
}

function initials(name: string) {
  const parts = name.split(/[\s@.]+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[1][0] : '')).toUpperCase() || '?'
}
