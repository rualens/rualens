import { AlertTriangle, Bell, Database, History, KeyRound, Settings2, Siren, Users } from 'lucide-react'
import type { ReactNode } from 'react'
import { Navigate, useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'

import { AlertRules, NotificationChannels } from '../components/NotificationSettings'
import { DataSettings } from '../components/DataSettings'
import { Access } from '../components/settings/Access'
import { AuditLog } from '../components/settings/AuditLog'
import { Danger } from '../components/settings/Danger'
import { General } from '../components/settings/General'
import { Members } from '../components/settings/Members'
import { PageHeader } from '../components/ui'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs'
import { useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'

type Section = { id: string; label: MessageKey; icon: ReactNode; admin?: boolean; render: () => ReactNode }

const sections: Section[] = [
  { id: 'general', label: msg('settings.tabs.general'), icon: <Settings2 />, render: () => <General /> },
  { id: 'members', label: msg('settings.tabs.members'), icon: <Users />, render: () => <Members /> },
  { id: 'access', label: msg('settings.tabs.access'), icon: <KeyRound />, render: () => <Access /> },
  { id: 'notifications', label: msg('settings.tabs.notifications'), icon: <Bell />, render: () => <NotificationChannels /> },
  { id: 'alerts', label: msg('alertsPage.rules'), icon: <Siren />, render: () => <AlertRules /> },
  { id: 'data', label: msg('settings.tabs.data'), icon: <Database />, render: () => <DataSettings /> },
  { id: 'audit', label: msg('settings.tabs.audit'), icon: <History />, admin: true, render: () => <AuditLog /> },
  { id: 'danger', label: msg('settings.tabs.danger'), icon: <AlertTriangle />, render: () => <Danger /> },
]

/** SettingsPage shows one section of the organization's settings per tab, at /settings/<section>. */
export default function SettingsPage() {
  const { t } = useTranslation()
  const { section = 'general' } = useParams()
  const { orgId, org, canAdmin } = useOrg()
  const navigate = useNavigate()
  const visible = sections.filter((s) => !s.admin || canAdmin)
  if (!visible.some((s) => s.id === section)) return <Navigate to={`/o/${orgId}/settings`} replace />
  return (
    <>
      <PageHeader title={t('nav.settings')} description={org?.name} />
      <Tabs value={section} onValueChange={(v) => navigate(`/o/${orgId}/settings${v === 'general' ? '' : `/${v}`}`)}>
        <TabsList aria-label={t('settings.sections')} className="mb-5">
          {visible.map((s) => (
            <TabsTrigger
              key={s.id}
              value={s.id}
              className={s.id === 'danger' ? 'ml-auto text-critical-ink data-[state=active]:border-critical data-[state=active]:text-critical-ink' : undefined}
            >
              <span className="[&>svg]:size-4" aria-hidden>
                {s.icon}
              </span>
              {t(s.label)}
            </TabsTrigger>
          ))}
        </TabsList>
        {visible.map((s) => (
          <TabsContent key={s.id} value={s.id} className="space-y-4">
            {s.id === section && s.render()}
          </TabsContent>
        ))}
      </Tabs>
    </>
  )
}
