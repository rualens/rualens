import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck, UserMinus, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { useMe } from '../../lib/hooks'
import type { InstanceAdmin, InstanceAdmins } from '../../lib/types'
import { Button, Card, CardHeader, ErrorBox, Field, Input, Modal, Spinner } from '../ui'
import { Switch } from '../ui/switch'
import { Locked } from './Locked'

const adminsKey = ['instance-admins']

/** Admins lists the instance administrators: the one set by RUALENS_ADMIN_EMAIL and those added here. */
export function Admins() {
  const { t } = useTranslation()
  const me = useMe()
  const admins = useQuery({ queryKey: adminsKey, queryFn: () => api.get<InstanceAdmins>('/instance/admins') })
  const [adding, setAdding] = useState(false)
  const myEmail = me.data?.user.email.toLowerCase()
  return (
    <>
      <Card>
        <CardHeader
          title={t('instance.tabs.admins')}
          description={t('instance.admins.description')}
          actions={
            <Button size="sm" variant="primary" onClick={() => setAdding(true)}>
              <UserPlus className="size-3.5" aria-hidden /> {t('instance.admins.add')}
            </Button>
          }
        />
        {admins.isPending ? (
          <Spinner />
        ) : admins.error ? (
          <div className="px-5 pb-5">
            <ErrorBox error={admins.error} />
          </div>
        ) : (
          <>
            {admins.data.security_emails_locked && (
              <div className="px-5 pb-4">
                <Locked
                  names={[admins.data.security_emails_env]}
                  text={t('instance.admins.securityLocked', { name: admins.data.security_emails_env })}
                />
              </div>
            )}
            <ul className="divide-y divide-line border-t border-line">
              {admins.data.admin_email && (
                <li className="flex flex-wrap items-center gap-x-4 gap-y-1.5 px-5 py-3">
                  <Avatar email={admins.data.admin_email} />
                  <div className="min-w-0 flex-1 basis-56">
                    <div className="flex items-center gap-2 truncate text-sm font-medium">
                      <span className="truncate">{admins.data.admin_email}</span>
                      {admins.data.admin_email.toLowerCase() === myEmail && <You />}
                    </div>
                    <SecurityEmails
                      path="/instance/admin-email"
                      email={admins.data.admin_email}
                      checked={admins.data.admin_email_security_emails}
                      locked={admins.data.security_emails_locked}
                    />
                  </div>
                  <span className="inline-flex items-center gap-1 text-xs text-ink-3">
                    <ShieldCheck className="size-3.5" aria-hidden />
                    {t('instance.admins.fromEnv', { name: 'RUALENS_ADMIN_EMAIL' })}
                  </span>
                </li>
              )}
              {admins.data.admins.map((a) => (
                <AdminRow key={a.user_id} a={a} you={a.user_id === me.data?.user.id} locked={admins.data.security_emails_locked} />
              ))}
              {admins.data.admins.length === 0 && (
                <li className="px-5 py-3 text-sm text-ink-3">{t('instance.admins.none')}</li>
              )}
            </ul>
          </>
        )}
      </Card>
      {adding && <AddDialog onClose={() => setAdding(false)} />}
    </>
  )
}

function You() {
  const { t } = useTranslation()
  return <span className="rounded bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium text-ink-2">{t('members.you')}</span>
}

function Avatar({ email }: { email: string }) {
  return (
    <span className="grid size-8 shrink-0 place-items-center rounded-full bg-surface-2 text-[11px] font-semibold text-ink-2" aria-hidden>
      {email.slice(0, 1).toUpperCase()}
    </span>
  )
}

/** SecurityEmails switches whether an administrator receives an email about each security release. */
function SecurityEmails({ path, email, checked, locked }: { path: string; email: string; checked: boolean; locked: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: (on: boolean) => api.patch(path, { security_emails: on }),
    onSuccess: (_, on) =>
      toast.success(t(on ? 'instance.admins.securityOn' : 'instance.admins.securityOff', { email })),
    onError: (e) => toast.error(e.message),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: adminsKey })
      void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
    },
  })
  return (
    <label className="mt-1.5 flex w-fit items-center gap-2 text-xs text-ink-2">
      <Switch
        checked={save.isPending ? save.variables : checked}
        disabled={locked || save.isPending}
        onCheckedChange={(on) => save.mutate(on)}
        aria-label={t('instance.admins.securityEmailsFor', { email })}
      />
      {t('instance.admins.securityEmails')}
    </label>
  )
}

function AdminRow({ a, you, locked }: { a: InstanceAdmin; you: boolean; locked: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const confirm = useConfirm()
  const remove = useMutation({
    mutationFn: () => api.delete(`/instance/admins/${a.user_id}`),
    onSuccess: () => toast.success(t('instance.admins.removed', { email: a.email })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: adminsKey })
      void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
      // Removing yourself may end your access to this page.
      if (you) void qc.invalidateQueries({ queryKey: ['me'] })
    },
  })
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1.5 px-5 py-3">
      <Avatar email={a.email} />
      <div className="min-w-0 flex-1 basis-56">
        <div className="flex items-center gap-2 truncate text-sm font-medium">
          <span className="truncate">{a.name || a.email}</span>
          {you && <You />}
        </div>
        {a.name && <div className="truncate text-xs text-ink-3">{a.email}</div>}
        <SecurityEmails path={`/instance/admins/${a.user_id}`} email={a.email} checked={a.security_emails} locked={locked} />
      </div>
      <span className="text-xs whitespace-nowrap text-ink-3">
        {a.added_by
          ? t('instance.admins.addedBy', { name: a.added_by, date: fmtDate(a.created_at) })
          : t('instance.admins.addedOn', { date: fmtDate(a.created_at) })}
      </span>
      <Button
        size="sm"
        variant="ghost"
        loading={remove.isPending}
        onClick={() =>
          confirm({
            title: t('confirm.title.removeAdmin'),
            message: t('instance.admins.removeConfirm', { email: a.email }),
            confirmLabel: t('confirm.remove'),
            action: () => remove.mutateAsync(),
          })
        }
      >
        <UserMinus className="size-3.5" aria-hidden /> {t('instance.admins.remove')}
      </Button>
    </li>
  )
}

function AddDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const add = useMutation({
    mutationFn: () => api.post('/instance/admins', { email: email.trim() }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: adminsKey })
      void qc.invalidateQueries({ queryKey: ['instance-audit-log'] })
      toast.success(t('instance.admins.added', { email: email.trim() }))
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      title={t('instance.admins.add')}
      description={t('instance.admins.addHelp')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" type="submit" form="instance-admin-form" loading={add.isPending}>
            {t('instance.admins.addShort')}
          </Button>
        </>
      }
    >
      <form
        id="instance-admin-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <Field label={t('notif.email')}>
          <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder={'name@example.com'} required autoFocus />
        </Field>
        {add.error && <ErrorBox error={add.error} />}
      </form>
    </Modal>
  )
}
