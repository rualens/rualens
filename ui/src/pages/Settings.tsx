import { AlertTriangle, Bell, Database, History, KeyRound, Settings2, Siren, Users } from 'lucide-react'
import type { ReactNode } from 'react'
import { Navigate, useNavigate, useParams } from 'react-router'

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

type Section = { id: string; label: string; icon: ReactNode; admin?: boolean; render: () => ReactNode }

const sections: Section[] = [
  { id: 'general', label: 'General', icon: <Settings2 />, render: () => <General /> },
  { id: 'members', label: 'Members', icon: <Users />, render: () => <Members /> },
  { id: 'access', label: 'Groups & tokens', icon: <KeyRound />, render: () => <Access /> },
  { id: 'notifications', label: 'Notifications', icon: <Bell />, render: () => <NotificationChannels /> },
  { id: 'alerts', label: 'Alert rules', icon: <Siren />, render: () => <AlertRules /> },
  { id: 'data', label: 'Data & privacy', icon: <Database />, render: () => <DataSettings /> },
  { id: 'audit', label: 'Audit log', icon: <History />, admin: true, render: () => <AuditLog /> },
  { id: 'danger', label: 'Danger zone', icon: <AlertTriangle />, render: () => <Danger /> },
]

/** SettingsPage shows one section of the organization's settings per tab, at /settings/<section>. */
export default function SettingsPage() {
  const { section = 'general' } = useParams()
  const { orgId, org, canAdmin } = useOrg()
  const navigate = useNavigate()
  const visible = sections.filter((s) => !s.admin || canAdmin)
  if (!visible.some((s) => s.id === section)) return <Navigate to={`/o/${orgId}/settings`} replace />
  return (
    <>
      <PageHeader title="Settings" description={org?.name} />
      <Tabs value={section} onValueChange={(v) => navigate(`/o/${orgId}/settings${v === 'general' ? '' : `/${v}`}`)}>
        <TabsList aria-label="Settings sections" className="mb-5">
          {visible.map((s) => (
            <TabsTrigger
              key={s.id}
              value={s.id}
              className={s.id === 'danger' ? 'ml-auto text-critical-ink data-[state=active]:border-critical data-[state=active]:text-critical-ink' : undefined}
            >
              <span className="[&>svg]:size-4" aria-hidden>
                {s.icon}
              </span>
              {s.label}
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
