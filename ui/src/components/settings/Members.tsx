import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Mail, RefreshCw, Send, UserMinus, UserPlus, Users } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { useConfig, useMe, useOrg } from '../../lib/hooks'
import type { Invitation, Member, Role } from '../../lib/types'
import { Badge, Button, Card, CardHeader, Dropdown, ErrorBox, Field, Input, MenuItem, MenuLabel, MenuSeparator, Modal, Spinner } from '../ui'
import { RoleChip, RoleChoice, RoleItems } from './Roles'

const allRoles: Role[] = ['viewer', 'admin', 'owner']

/** useMembers loads the members and pending invitations of the organization. */
function useMembers() {
  const { orgId, base } = useOrg()
  return useQuery({
    queryKey: ['members', orgId],
    queryFn: () => api.get<{ members: Member[]; invitations: Invitation[] }>(`${base}/members`),
  })
}

/** Members lists who can access the organization and the invitations still pending. */
export function Members() {
  const { t } = useTranslation()
  const { canAdmin } = useOrg()
  const data = useMembers()
  const [inviting, setInviting] = useState(false)
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title={t('settings.tabs.members')}
          description={t('members.description')}
          actions={
            canAdmin && (
              <Button size="sm" variant="primary" onClick={() => setInviting(true)}>
                <UserPlus className="size-3.5" aria-hidden /> {t('members.invite')}
              </Button>
            )
          }
        />
        {data.isPending ? (
          <Spinner />
        ) : data.error ? (
          <div className="px-5 pb-5">
            <ErrorBox error={data.error} />
          </div>
        ) : (
          <ul className="divide-y divide-line border-t border-line">
            {data.data.members.map((m) => (
              <MemberRow key={m.user_id} m={m} />
            ))}
          </ul>
        )}
        <p className="border-t border-line px-5 py-3 text-xs text-ink-3">
          {t('members.rolesLegend')}
        </p>
      </Card>
      {data.data && data.data.invitations.length > 0 && <Invitations invitations={data.data.invitations} />}
      {inviting && <InviteDialog onClose={() => setInviting(false)} />}
    </div>
  )
}

function Avatar({ text, icon }: { text?: string; icon?: ReactNode }) {
  return (
    <span className="grid size-8 shrink-0 place-items-center rounded-full bg-surface-2 text-[11px] font-semibold text-ink-2" aria-hidden>
      {icon ?? text}
    </span>
  )
}

const initials = (s: string) =>
  s
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join('')

function MemberRow({ m }: { m: Member }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin, isOwner } = useOrg()
  const me = useMe()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const you = m.user_id === me.data?.user.id
  const invalidate = () => qc.invalidateQueries({ queryKey: ['members', orgId] })
  const changeRole = useMutation({
    mutationFn: (role: Role) => api.patch(`${base}/members/${m.user_id}`, { role }),
    onSuccess: (_, r) => toast.success(t('members.roleChanged', { name: m.name || m.email, role: r })),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/members/${m.user_id}`),
    onSuccess: () => toast.success(t('members.removed', { name: m.name || m.email })),
    onSettled: invalidate,
  })
  const fromGroup = m.source === 'idp'
  const confirm = useConfirm()
  const confirmRemove = () =>
    confirm({
      title: t('confirm.title.removeMember'),
      message: fromGroup
        ? t('members.removeGroupConfirm', { email: m.email })
        : t('members.removeConfirm', { email: m.email }),
      confirmLabel: t('confirm.remove'),
      action: () => remove.mutateAsync(),
    })

  return (
    <li className="flex items-center gap-3 px-5 py-3">
      <Avatar text={initials(m.name || m.email)} />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-1.5">
        <div className="min-w-0 flex-1 basis-56">
          <div className="flex items-center gap-2 truncate text-sm font-medium">
            <span className="truncate">{m.name || m.email}</span>
            {you && <span className="rounded bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium text-ink-2">{t('members.you')}</span>}
          </div>
          {m.name && <div className="truncate text-xs text-ink-3">{m.email}</div>}
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <RoleChip role={m.role} />
          {fromGroup && (
            <Link
              to={`/o/${orgId}/settings/access`}
              className="inline-flex items-center gap-1 text-xs text-ink-3 hover:text-ink hover:underline"
              title={t('members.fromGroupHelp')}
            >
              <Users className="size-3.5" aria-hidden /> {t('members.fromGroup')}
            </Link>
          )}
          <span className="text-xs whitespace-nowrap text-ink-3">{t('members.since', { date: fmtDate(m.created_at) })}</span>
        </div>
      </div>
      <div className="w-8 shrink-0">
        {canAdmin && !you && (
          <Dropdown
            label={t('members.actions', { email: m.email })}
            align="end"
            triggerClassName="size-8 justify-center hover:bg-surface-2"
            trigger={<Ellipsis className="size-4" aria-hidden />}
          >
            {(close) => (
              <>
                {fromGroup ? (
                  <>
                    <MenuLabel>{t('members.fromGroupHelp')}</MenuLabel>
                    <MenuItem
                      icon={<Users />}
                      onClick={() => {
                        close()
                        navigate(`/o/${orgId}/settings/access`)
                      }}
                    >
                      {t('members.openMappings')}
                    </MenuItem>
                  </>
                ) : (
                  isOwner && (
                    <RoleItems
                      current={m.role}
                      roles={allRoles}
                      onPick={(r) => {
                        close()
                        if (r !== m.role) changeRole.mutate(r)
                      }}
                    />
                  )
                )}
                <MenuSeparator />
                <MenuItem
                  icon={<UserMinus />}
                  tone="danger"
                  onClick={() => {
                    close()
                    confirmRemove()
                  }}
                >
                  {t('members.remove')}
                </MenuItem>
              </>
            )}
          </Dropdown>
        )}
      </div>
    </li>
  )
}

function Invitations({ invitations }: { invitations: Invitation[] }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader title={t('members.pending')} description={t('members.pendingHelp')} />
      <ul className="divide-y divide-line border-t border-line">
        {invitations.map((i) => (
          <InvitationRow key={i.id} i={i} />
        ))}
      </ul>
    </Card>
  )
}

function InvitationRow({ i }: { i: Invitation }) {
  const { t } = useTranslation()
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const canEmail = useConfig().features.email
  const invalidate = () => qc.invalidateQueries({ queryKey: ['members', orgId] })
  const [now] = useState(() => Date.now())
  const expired = Date.parse(i.expires_at) <= now
  const resend = useMutation({
    mutationFn: () => api.post(`${base}/invitations/${i.id}/resend`),
    onSuccess: () => toast.success(t('members.resent', { email: i.email })),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const renew = useMutation({
    mutationFn: () => api.post(`${base}/invitations`, { email: i.email, role: i.role }),
    onSuccess: () => toast.success(t('members.renewed', { email: i.email })),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const revoke = useMutation({
    mutationFn: () => api.delete(`${base}/invitations/${i.id}`),
    onSuccess: () => toast.success(t('members.revoked', { email: i.email })),
    onSettled: invalidate,
  })
  const confirm = useConfirm()
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
      <div className="flex min-w-0 flex-1 basis-60 items-center gap-3">
        <Avatar icon={<Mail className="size-4" />} />
        <div className="min-w-0">
          <div className="truncate text-sm font-medium">{i.email}</div>
          <div className="truncate text-xs text-ink-3">
            {i.invited_by ? t('members.invitedBy', { name: i.invited_by }) : t('members.invited')} · {fmtDate(i.created_at)}
          </div>
        </div>
      </div>
      <RoleChip role={i.role} />
      <span className="text-xs whitespace-nowrap">
        {expired ? (
          <Badge tone="warning">{t('members.expired')}</Badge>
        ) : (
          <span className="text-ink-3">{t('members.expires', { date: fmtDate(i.expires_at) })}</span>
        )}
      </span>
      {canAdmin && (
        <div className="ml-auto flex gap-1.5">
          {canEmail ? (
            <Button size="sm" loading={resend.isPending} onClick={() => resend.mutate()}>
              <Send className="size-3.5" aria-hidden /> {t('members.resend')}
            </Button>
          ) : (
            expired && (
              <Button size="sm" loading={renew.isPending} onClick={() => renew.mutate()}>
                <RefreshCw className="size-3.5" aria-hidden /> {t('members.renew')}
              </Button>
            )
          )}
          <Button
            size="sm"
            variant="ghost"
            loading={revoke.isPending}
            onClick={() =>
              confirm({
                title: t('confirm.title.revokeInvitation'),
                message: t('members.revokeConfirm', { email: i.email }),
                confirmLabel: t('confirm.revoke'),
                action: () => revoke.mutateAsync(),
              })
            }
          >
            {t('sendersPage.revoke')}
          </Button>
        </div>
      )}
    </li>
  )
}

function InviteDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const canEmail = useConfig().features.email
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const invite = useMutation({
    mutationFn: () => api.post(`${base}/invitations`, { email: email.trim(), role }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['members', orgId] })
      toast.success(canEmail ? t('members.sent', { email: email.trim() }) : t('members.canJoin', { email: email.trim() }))
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title={t('members.invite')}
      description={t('members.inviteHelp')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" type="submit" form="invite-form" loading={invite.isPending}>
            {canEmail ? t('members.send') : t('members.inviteShort')}
          </Button>
        </>
      }
    >
      <form
        id="invite-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          invite.mutate()
        }}
      >
        <Field label={t('notif.email')} hint={canEmail ? undefined : t('members.noEmail')}>
          <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder={'name@example.com'} required autoFocus />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">{t('roles.role')}</span>
          <RoleChoice value={role} roles={isOwner ? allRoles : ['viewer', 'admin']} onChange={setRole} />
        </div>
        {invite.error && <ErrorBox error={invite.error} />}
      </form>
    </Modal>
  )
}
