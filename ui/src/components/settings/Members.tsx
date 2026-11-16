import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Mail, RefreshCw, Send, UserMinus, UserPlus, Users } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'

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
  const { canAdmin } = useOrg()
  const data = useMembers()
  const [inviting, setInviting] = useState(false)
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Members"
          description="Invited users join after signing in with the invited, verified email address."
          actions={
            canAdmin && (
              <Button size="sm" variant="primary" onClick={() => setInviting(true)}>
                <UserPlus className="size-3.5" aria-hidden /> Invite member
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
          Owner: everything · Admin: manage domains, sources and alerts · Viewer: read reports and statistics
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
  const { orgId, base, canAdmin, isOwner } = useOrg()
  const me = useMe()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const you = m.user_id === me.data?.user.id
  const invalidate = () => qc.invalidateQueries({ queryKey: ['members', orgId] })
  const changeRole = useMutation({
    mutationFn: (role: Role) => api.patch(`${base}/members/${m.user_id}`, { role }),
    onSuccess: (_, r) => toast.success(`${m.name || m.email} is now ${r === 'viewer' ? 'a viewer' : `an ${r}`}`),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/members/${m.user_id}`),
    onSuccess: () => toast.success(`${m.name || m.email} removed`),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const fromGroup = m.source === 'idp'
  const confirmRemove = () =>
    confirm(
      fromGroup
        ? `Remove ${m.email}? They lose access now, but join again at their next sign-in while they are in a mapped group. Remove them from the group in your identity provider to keep them out.`
        : `Remove ${m.email}? They lose access to this organization right away. Their past actions stay in the audit log.`,
    ) && remove.mutate()

  return (
    <li className="flex items-center gap-3 px-5 py-3">
      <Avatar text={initials(m.name || m.email)} />
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-1.5">
        <div className="min-w-0 flex-1 basis-56">
          <div className="flex items-center gap-2 truncate text-sm font-medium">
            <span className="truncate">{m.name || m.email}</span>
            {you && <span className="rounded bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium text-ink-2">You</span>}
          </div>
          {m.name && <div className="truncate text-xs text-ink-3">{m.email}</div>}
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <RoleChip role={m.role} />
          {fromGroup && (
            <Link
              to={`/o/${orgId}/settings/access`}
              className="inline-flex items-center gap-1 text-xs text-ink-3 hover:text-ink hover:underline"
              title="The role comes from a group mapping. Change it there."
            >
              <Users className="size-3.5" aria-hidden /> from group
            </Link>
          )}
          <span className="text-xs whitespace-nowrap text-ink-3">Since {fmtDate(m.created_at)}</span>
        </div>
      </div>
      <div className="w-8 shrink-0">
        {canAdmin && !you && (
          <Dropdown
            label={`Actions for ${m.email}`}
            align="end"
            triggerClassName="size-8 justify-center hover:bg-surface-2"
            trigger={<Ellipsis className="size-4" aria-hidden />}
          >
            {(close) => (
              <>
                {fromGroup ? (
                  <>
                    <MenuLabel>The role comes from a group mapping. Change it there.</MenuLabel>
                    <MenuItem
                      icon={<Users />}
                      onClick={() => {
                        close()
                        navigate(`/o/${orgId}/settings/access`)
                      }}
                    >
                      Open group mappings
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
                  Remove from organization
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
  return (
    <Card>
      <CardHeader title="Pending invitations" description="Invitations expire after 7 days. Resending or inviting again renews them." />
      <ul className="divide-y divide-line border-t border-line">
        {invitations.map((i) => (
          <InvitationRow key={i.id} i={i} />
        ))}
      </ul>
    </Card>
  )
}

function InvitationRow({ i }: { i: Invitation }) {
  const { orgId, base, canAdmin } = useOrg()
  const qc = useQueryClient()
  const canEmail = useConfig().features.email
  const invalidate = () => qc.invalidateQueries({ queryKey: ['members', orgId] })
  const [now] = useState(() => Date.now())
  const expired = Date.parse(i.expires_at) <= now
  const resend = useMutation({
    mutationFn: () => api.post(`${base}/invitations/${i.id}/resend`),
    onSuccess: () => toast.success(`Invitation sent again to ${i.email}`),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const renew = useMutation({
    mutationFn: () => api.post(`${base}/invitations`, { email: i.email, role: i.role }),
    onSuccess: () => toast.success(`Invitation for ${i.email} renewed`),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const revoke = useMutation({
    mutationFn: () => api.delete(`${base}/invitations/${i.id}`),
    onSuccess: () => toast.success(`Invitation for ${i.email} revoked`),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
      <div className="flex min-w-0 flex-1 basis-60 items-center gap-3">
        <Avatar icon={<Mail className="size-4" />} />
        <div className="min-w-0">
          <div className="truncate text-sm font-medium">{i.email}</div>
          <div className="truncate text-xs text-ink-3">
            {i.invited_by ? `Invited by ${i.invited_by}` : 'Invited'} · {fmtDate(i.created_at)}
          </div>
        </div>
      </div>
      <RoleChip role={i.role} />
      <span className="text-xs whitespace-nowrap">
        {expired ? <Badge tone="warning">Expired</Badge> : <span className="text-ink-3">Expires {fmtDate(i.expires_at)}</span>}
      </span>
      {canAdmin && (
        <div className="ml-auto flex gap-1.5">
          {canEmail ? (
            <Button size="sm" loading={resend.isPending} onClick={() => resend.mutate()}>
              <Send className="size-3.5" aria-hidden /> Resend
            </Button>
          ) : (
            expired && (
              <Button size="sm" loading={renew.isPending} onClick={() => renew.mutate()}>
                <RefreshCw className="size-3.5" aria-hidden /> Renew
              </Button>
            )
          )}
          <Button
            size="sm"
            variant="ghost"
            loading={revoke.isPending}
            onClick={() =>
              confirm(`Revoke the invitation for ${i.email}? It stops working right away. You can invite them again later.`) &&
              revoke.mutate()
            }
          >
            Revoke
          </Button>
        </div>
      )}
    </li>
  )
}

function InviteDialog({ onClose }: { onClose: () => void }) {
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const canEmail = useConfig().features.email
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const invite = useMutation({
    mutationFn: () => api.post(`${base}/invitations`, { email: email.trim(), role }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['members', orgId] })
      toast.success(canEmail ? `Invitation sent to ${email.trim()}` : `${email.trim()} can join at their next sign-in`)
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title="Invite member"
      description="They join after signing in with this verified email address."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" type="submit" form="invite-form" loading={invite.isPending}>
            {canEmail ? 'Send invitation' : 'Invite'}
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
        <Field label="Email" hint={canEmail ? undefined : 'Email is not configured: tell them to sign in, the invitation is shown there.'}>
          <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" required autoFocus />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">Role</span>
          <RoleChoice value={role} roles={isOwner ? allRoles : ['viewer', 'admin']} onChange={setRole} />
        </div>
        {invite.error && <ErrorBox error={invite.error} />}
      </form>
    </Modal>
  )
}
