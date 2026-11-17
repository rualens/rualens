import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Building2, LogOut, Mail } from 'lucide-react'
import { useState } from 'react'
import { useAuth } from 'react-oidc-context'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { RoleChip } from '../components/settings/Roles'
import { OrgAvatar } from '../components/Sidebar'
import { Button, Card, CardHeader, EmptyState, ErrorBox, Field, Input, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { fmtRelative } from '../lib/format'
import { useMe } from '../lib/hooks'
import { roleLabels } from '../lib/roles'
import type { OrgSummary, PendingInvitation } from '../lib/types'

/** Welcome is the full-screen start page: invitations, the user's organizations and creating one. */
export default function WelcomePage() {
  const { t } = useTranslation()
  const me = useMe()
  const auth = useAuth()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')

  const create = useMutation({
    mutationFn: () => api.post<OrgSummary>('/orgs', { name: name.trim() }),
    onSuccess: async (org) => {
      await qc.invalidateQueries({ queryKey: ['me'] })
      // The dashboard of a new organization walks through the first steps.
      navigate(`/o/${org.id}`)
    },
  })
  const resolve = useMutation({
    mutationFn: (v: { invitation: PendingInvitation; accept: boolean }) =>
      api.post(`/invitations/${v.invitation.id}/${v.accept ? 'accept' : 'decline'}`),
    onSuccess: async (_, { invitation: i, accept }) => {
      await qc.invalidateQueries({ queryKey: ['me'] })
      if (accept) {
        toast.success(t('welcome.joined', { name: i.org_name }))
        navigate(`/o/${i.org_id}`)
      } else {
        toast.success(t('welcome.declined', { name: i.org_name }))
      }
    },
    onError: (e) => toast.error(e.message),
  })

  if (me.isPending) return <Spinner />
  if (me.error)
    return (
      <div className="mx-auto mt-[15vh] max-w-md px-4">
        <ErrorBox error={me.error} />
      </div>
    )
  const { user, orgs, invitations, org_creation } = me.data
  const firstName = user.name?.split(' ')[0]

  return (
    <div className="min-h-dvh bg-bg">
      <div className="mx-auto flex max-w-160 flex-col gap-4 px-4 pt-[8vh] pb-20">
        <span className="flex items-center gap-2 text-[17px] font-semibold tracking-tight">
          <img src="/favicon.svg" alt="" className="size-7" />
          RuaLens
        </span>
        <header className="pt-3 pb-1">
          <h1 className="text-[28px] leading-tight font-medium tracking-tight max-sm:text-2xl">
            {firstName ? t('welcome.titleName', { name: firstName }) : t('welcome.title')}
          </h1>
          <p className="mt-1 text-sm text-ink-2">{t('welcome.description')}</p>
        </header>

        {invitations.length > 0 && (
          <Card>
            <CardHeader
              title={t('welcome.invitations')}
              description={t('welcome.invitedYou', { count: invitations.length })}
            />
            <ul>
              {invitations.map((i) => {
                const busy = resolve.isPending && resolve.variables?.invitation.id === i.id
                return (
                  <li key={i.id} className="flex flex-wrap items-center gap-3 border-t border-line px-5 py-3.5">
                    <OrgAvatar org={{ name: i.org_name, logo_url: null }} className="size-9 text-xs" />
                    <div className="min-w-0 flex-1 basis-48">
                      <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                        {i.org_name} <RoleChip role={i.role} />
                      </p>
                      <p className="mt-0.5 text-[12.5px] text-ink-3 [overflow-wrap:anywhere]">
                        {i.invited_by ? t('members.invitedBy', { name: i.invited_by }) : t('members.invited')} ·{' '}
                        {t('welcome.expires', { when: fmtRelative(i.expires_at) })}
                      </p>
                    </div>
                    <div className="flex gap-2 max-sm:w-full max-sm:justify-end">
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={resolve.isPending}
                        onClick={() => resolve.mutate({ invitation: i, accept: false })}
                      >
                        {t('welcome.decline')}
                      </Button>
                      <Button
                        size="sm"
                        variant="primary"
                        loading={busy && resolve.variables?.accept}
                        disabled={resolve.isPending}
                        onClick={() => resolve.mutate({ invitation: i, accept: true })}
                      >
                        {t('welcome.accept')}
                      </Button>
                    </div>
                  </li>
                )
              })}
            </ul>
          </Card>
        )}

        {orgs.length > 0 && (
          <Card>
            <CardHeader title={t('welcome.yourOrgs')} />
            <ul>
              {orgs.map((o) => (
                <li key={o.id} className="border-t border-line">
                  <Link
                    to={`/o/${o.id}`}
                    className="group flex items-center gap-3 px-5 py-3 hover:bg-surface-2 focus-visible:bg-surface-2 focus-visible:outline-none"
                  >
                    <OrgAvatar org={o} className="size-9 text-xs" />
                    <span className="min-w-0 flex-1 leading-tight">
                      <span className="block truncate text-sm font-medium">{o.name}</span>
                      <span className="mt-0.5 block truncate text-[12.5px] text-ink-3">
                        {t(roleLabels[o.role])} · {t('orgSwitcher.domains', { count: o.domains })}
                      </span>
                    </span>
                    <ArrowRight className="size-4 shrink-0 text-ink-3 transition-transform group-hover:translate-x-0.5" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          </Card>
        )}

        {org_creation ? (
          <Card>
            <CardHeader
              title={t('welcome.create')}
              description={orgs.length ? t('welcome.createAnother') : t('welcome.createFirst')}
            />
            <form
              className="flex flex-wrap items-end gap-3 px-5 pb-5"
              onSubmit={(e) => {
                e.preventDefault()
                create.mutate()
              }}
            >
              <div className="min-w-52 flex-1">
                <Field label={t('domains.name')}>
                  <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={'Acme Corp'} required maxLength={100} />
                </Field>
              </div>
              <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
                <Building2 className="size-4" aria-hidden /> {t('tokens.createShort')}
              </Button>
              {create.error && (
                <div className="w-full">
                  <ErrorBox error={create.error} />
                </div>
              )}
            </form>
          </Card>
        ) : (
          orgs.length === 0 &&
          invitations.length === 0 && (
            <Card>
              <EmptyState icon={<Mail />} title={t('welcome.noOrg')}>
                {t('welcome.noOrgHelp', { email: user.email })}
              </EmptyState>
            </Card>
          )
        )}

        <p className="flex flex-wrap items-center gap-x-3 gap-y-1 px-1 pt-2 text-[13px] text-ink-3">
          <span className="min-w-0 [overflow-wrap:anywhere]">{t('welcome.signedInAs', { email: user.email })}</span>
          <button
            type="button"
            className="inline-flex items-center gap-1 rounded hover:text-ink"
            onClick={() => void auth.signoutRedirect()}
          >
            <LogOut className="size-3.5" aria-hidden /> {t('userMenu.signOut')}
          </button>
        </p>
      </div>
    </div>
  )
}
