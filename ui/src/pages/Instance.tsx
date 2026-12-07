import { Activity, Building2, History, Inbox, Mail, ShieldCheck } from 'lucide-react'
import type { ReactNode } from 'react'
import { Navigate, useNavigate, useParams } from 'react-router'
import { useTranslation } from 'react-i18next'

import { Admins } from '../components/instance/Admins'
import { Email } from '../components/instance/Email'
import { General } from '../components/instance/General'
import { MailboxApps } from '../components/instance/MailboxApps'
import { InstanceAttention } from '../components/InstanceAttention'
import { Status } from '../components/instance/Status'
import { AuditLog } from '../components/settings/AuditLog'
import { PageHeader, Spinner } from '../components/ui'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs'
import { useMe, useOrg } from '../lib/hooks'
import { msg, type MessageKey } from '../lib/i18n'

type Section = { id: string; label: MessageKey; icon: ReactNode; render: () => ReactNode }

const sections: Section[] = [
  { id: 'admins', label: msg('instance.tabs.admins'), icon: <ShieldCheck />, render: () => <Admins /> },
  { id: 'general', label: msg('instance.tabs.general'), icon: <Building2 />, render: () => <General /> },
  { id: 'email', label: msg('instance.tabs.email'), icon: <Mail />, render: () => <Email /> },
  { id: 'apps', label: msg('instance.tabs.apps'), icon: <Inbox />, render: () => <MailboxApps /> },
  { id: 'status', label: msg('instance.tabs.status'), icon: <Activity />, render: () => <Status /> },
  { id: 'audit', label: msg('settings.tabs.audit'), icon: <History />, render: () => <AuditLog scope="instance" /> },
]

/**
 * InstancePage shows the settings shared by every organization of the instance, one section per tab
 * at /instance/<section>, to instance administrators.
 */
export default function InstancePage() {
  const { t } = useTranslation()
  const { section = 'admins' } = useParams()
  const { orgId } = useOrg()
  const me = useMe()
  const navigate = useNavigate()
  if (!me.data) return <Spinner />
  if (!me.data.instance_admin) return <Navigate to={`/o/${orgId}`} replace />
  if (!sections.some((s) => s.id === section)) return <Navigate to={`/o/${orgId}/instance`} replace />
  return (
    <>
      <PageHeader title={t('nav.instance')} description={t('instance.description')} />
      <Tabs value={section} onValueChange={(v) => navigate(`/o/${orgId}/instance${v === 'admins' ? '' : `/${v}`}`)}>
        <TabsList aria-label={t('instance.sections')} className="mb-5">
          {sections.map((s) => (
            <TabsTrigger key={s.id} value={s.id}>
              <span className="[&>svg]:size-4" aria-hidden>
                {s.icon}
              </span>
              {t(s.label)}
              {s.id === 'status' && <InstanceAttention />}
            </TabsTrigger>
          ))}
        </TabsList>
        {sections.map((s) => (
          <TabsContent key={s.id} value={s.id} className="space-y-4">
            {s.id === section && s.render()}
          </TabsContent>
        ))}
      </Tabs>
    </>
  )
}
