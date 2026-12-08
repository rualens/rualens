import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from 'react-oidc-context'
import { Navigate, Route, Routes, useLocation } from 'react-router'

import { Layout } from './components/Layout'
import { ErrorBox, Spinner } from './components/ui'
import { useMe } from './lib/hooks'
import { matchLanguage, setLanguage } from './lib/i18n'
import AlertsPage from './pages/Alerts'
import DashboardPage from './pages/Dashboard'
import DNSProvidersPage from './pages/DNSProviders'
import DomainDetailPage from './pages/DomainDetail'
import DomainsPage from './pages/Domains'
import ForensicPage from './pages/Forensic'
import ForensicDetailPage from './pages/ForensicDetail'
import InstancePage from './pages/Instance'
import ReportDetailPage from './pages/ReportDetail'
import ReportsPage from './pages/Reports'
import SendersPage from './pages/Senders'
import SettingsPage from './pages/Settings'
import SourcesPage from './pages/Sources'
import TLSPage from './pages/TLS'
import TLSReportDetailPage from './pages/TLSReportDetail'
import WelcomePage from './pages/Welcome'

export default function App() {
  const { t, i18n } = useTranslation()
  const auth = useAuth()
  const location = useLocation()
  const isCallback = location.pathname === '/auth/callback'

  useEffect(() => {
    if (!auth.isLoading && !auth.isAuthenticated && !auth.activeNavigator && !auth.error && !isCallback) {
      void auth.signinRedirect({ state: { returnTo: location.pathname + location.search } })
    }
  }, [auth, isCallback, location])

  if (auth.error) {
    return (
      <div className="mx-auto mt-[15vh] max-w-md space-y-3 px-4">
        <ErrorBox error={auth.error} />
        <button className="text-sm text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current" onClick={() => void auth.signinRedirect()}>
          {t('auth.signInAgain')}
        </button>
      </div>
    )
  }
  if (!auth.isAuthenticated) return <Spinner label={t('auth.signingIn')} />

  return (
    <>
      <LanguageSync />
      {/* A new language remounts the pages, so labels made outside render follow it too. */}
      <Routes key={i18n.language}>
        <Route path="/" element={<Home />} />
        <Route path="/auth/callback" element={<Callback />} />
        <Route path="/welcome" element={<WelcomePage />} />
        <Route path="/o/:orgId" element={<Layout />}>
          <Route index element={<DashboardPage />} />
          <Route path="alerts" element={<AlertsPage />} />
          <Route path="reports" element={<ReportsPage />} />
          <Route path="reports/:reportId" element={<ReportDetailPage />} />
          <Route path="forensic" element={<ForensicPage />} />
          <Route path="forensic/:reportId" element={<ForensicDetailPage />} />
          <Route path="tls" element={<TLSPage />} />
          <Route path="tls/:reportId" element={<TLSReportDetailPage />} />
          <Route path="domains" element={<DomainsPage />} />
          <Route path="domains/:domainId" element={<DomainDetailPage />} />
          <Route path="senders" element={<SendersPage />} />
          <Route path="sources" element={<SourcesPage />} />
          <Route path="dns" element={<DNSProvidersPage />} />
          <Route path="upload" element={<Navigate to="../reports?import=1" relative="path" replace />} />
          <Route path="settings/audit-log" element={<AuditLogRedirect />} />
          <Route path="settings/:section?" element={<SettingsPage />} />
          <Route path="instance/:section?" element={<InstancePage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </>
  )
}

/** LanguageSync applies the language the user chose, once /me says which. */
function LanguageSync() {
  const me = useMe()
  const { i18n } = useTranslation()
  const chosen = matchLanguage(me.data?.user.locale)
  useEffect(() => {
    if (chosen && chosen !== i18n.language) void setLanguage(chosen)
  }, [chosen, i18n.language])
  return null
}

/** Callback resumes navigation where the login started. */
function Callback() {
  const auth = useAuth()
  const returnTo = (auth.user?.state as { returnTo?: string } | undefined)?.returnTo
  return <Navigate to={returnTo && returnTo.startsWith('/') && !returnTo.startsWith('/auth/') ? returnTo : '/'} replace />
}

/** Home sends users to their last organization, or to onboarding. */
function Home() {
  const me = useMe()
  if (me.isPending) return <Spinner />
  if (me.error) return <div className="mx-auto mt-[15vh] max-w-md px-4"><ErrorBox error={me.error} /></div>
  const last = localStorage.getItem('rualens.org')
  const org = me.data.orgs.find((o) => o.id === last) ?? me.data.orgs[0]
  if (!org || me.data.invitations.length > 0) return <Navigate to="/welcome" replace />
  return <Navigate to={`/o/${org.id}`} replace />
}

/** AuditLogRedirect keeps old links to the audit log page, with their filters, working. */
function AuditLogRedirect() {
  const { search } = useLocation()
  return <Navigate to={{ pathname: '../audit', search }} relative="path" replace />
}
