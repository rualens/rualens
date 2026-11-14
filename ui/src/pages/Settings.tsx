import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { History, Send, Trash2, Users, XCircle } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'

import { APITokens } from '../components/APITokens'
import { DataSettings } from '../components/DataSettings'
import { AlertRules, NotificationChannels } from '../components/NotificationSettings'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Field, Input, PageHeader, Select, Spinner, Table, Td, Th } from '../components/ui'
import { api } from '../lib/api'
import { fmtDate } from '../lib/format'
import { useConfig, useMe, useOrg } from '../lib/hooks'
import type { GroupMapping, GroupMappingInput, Invitation, Member, Role } from '../lib/types'

export default function SettingsPage() {
  const { orgId, org, canAdmin, isOwner } = useOrg()
  return (
    <>
      <PageHeader
        title="Settings"
        description={org?.name}
        actions={
          canAdmin && (
            <Link to={`/o/${orgId}/settings/audit-log`}>
              <Button>
                <History className="size-4" aria-hidden /> Audit log
              </Button>
            </Link>
          )
        }
      />
      <div className="space-y-5">
        {canAdmin && <OrgName />}
        <Members />
        <GroupMappings />
        {canAdmin && <APITokens />}
        <NotificationChannels />
        <AlertRules />
        <DataSettings />
        {isOwner && <DangerZone />}
        {!isOwner && <LeaveOrg />}
      </div>
    </>
  )
}

function OrgName() {
  const { org, base } = useOrg()
  const qc = useQueryClient()
  const [name, setName] = useState(org?.name ?? '')
  const save = useMutation({
    mutationFn: () => api.patch(`${base}`, { name }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me'] }),
  })
  return (
    <Card>
      <CardHeader title="Organization" />
      <form
        className="flex flex-wrap items-end gap-3 px-4 py-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <div className="w-full max-w-sm">
          <Field label="Name">
            <Input value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} />
          </Field>
        </div>
        <Button type="submit" loading={save.isPending} disabled={name === org?.name}>
          Save
        </Button>
        {save.error && <ErrorBox error={save.error} />}
      </form>
    </Card>
  )
}

const roleHelp: Record<Role, string> = {
  viewer: 'Viewer: read reports and statistics',
  admin: 'Admin: also manage domains, sources and members',
  owner: 'Owner: full control, including deleting the organization',
}

function Members() {
  const { orgId, base, canAdmin, isOwner } = useOrg()
  const me = useMe()
  const qc = useQueryClient()
  const data = useQuery({
    queryKey: ['members', orgId],
    queryFn: () => api.get<{ members: Member[]; invitations: Invitation[] }>(`${base}/members`),
  })
  const invalidate = () => qc.invalidateQueries({ queryKey: ['members', orgId] })
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const invite = useMutation({
    mutationFn: () => api.post(`${base}/invitations`, { email, role }),
    onSuccess: () => {
      setEmail('')
      void invalidate()
    },
  })
  const changeRole = useMutation({
    mutationFn: (v: { userId: string; role: Role }) => api.patch(`${base}/members/${v.userId}`, { role: v.role }),
    onSettled: invalidate,
  })
  const removeMember = useMutation({
    mutationFn: (userId: string) => api.delete(`${base}/members/${userId}`),
    onSettled: invalidate,
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/invitations/${id}`),
    onSettled: invalidate,
  })
  const canEmail = useConfig().features.email
  const resend = useMutation({ mutationFn: (id: string) => api.post(`${base}/invitations/${id}/resend`) })
  const mutationError = changeRole.error ?? removeMember.error ?? revoke.error

  return (
    <Card>
      <CardHeader title="Members" description="Invited users join after signing in with the invited, verified email address." />
      {data.isPending ? (
        <Spinner />
      ) : data.error ? (
        <div className="p-4">
          <ErrorBox error={data.error} />
        </div>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>User</Th>
              <Th>Role</Th>
              <Th>Since</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {data.data.members.map((m) => (
              <tr key={m.user_id}>
                <Td>
                  <div className="font-medium">{m.name || m.email}</div>
                  {m.name && <div className="text-xs text-ink-3">{m.email}</div>}
                </Td>
                <Td>
                  {isOwner && m.user_id !== me.data?.user.id && m.source === 'manual' ? (
                    <Select
                      value={m.role}
                      onChange={(e) => changeRole.mutate({ userId: m.user_id, role: e.target.value as Role })}
                      aria-label={`Role of ${m.email}`}
                    >
                      <option value="viewer">viewer</option>
                      <option value="admin">admin</option>
                      <option value="owner">owner</option>
                    </Select>
                  ) : (
                    <Badge>{m.role}</Badge>
                  )}
                  {m.source === 'idp' && <FromGroup />}
                </Td>
                <Td className="text-ink-2">{fmtDate(m.created_at)}</Td>
                <Td className="text-right">
                  {canAdmin && m.user_id !== me.data?.user.id && m.source === 'manual' && (
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={`Remove ${m.email}`}
                      onClick={() => confirm(`Remove ${m.email}?`) && removeMember.mutate(m.user_id)}
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  )}
                </Td>
              </tr>
            ))}
            {data.data.invitations.map((i) => (
              <tr key={i.id}>
                <Td>
                  <div>{i.email}</div>
                  <div className="text-xs text-ink-3">invitation pending</div>
                </Td>
                <Td>
                  <Badge>{i.role}</Badge>
                </Td>
                <Td className="text-ink-2">{fmtDate(i.created_at)}</Td>
                <Td className="text-right whitespace-nowrap">
                  {canAdmin && canEmail && (
                    <Button
                      size="sm"
                      className="mr-1"
                      loading={resend.isPending && resend.variables === i.id}
                      onClick={() => resend.mutate(i.id)}
                    >
                      <Send className="size-3.5" /> Resend
                    </Button>
                  )}
                  {canAdmin && (
                    <Button size="sm" variant="ghost" aria-label={`Revoke invitation for ${i.email}`} onClick={() => revoke.mutate(i.id)}>
                      <Trash2 className="size-4" />
                    </Button>
                  )}
                  {resend.variables === i.id && !resend.isPending && (
                    <div className="mt-1.5 flex justify-end whitespace-normal">
                      {resend.isSuccess ? (
                        <Badge tone="good">invitation email sent</Badge>
                      ) : resend.error ? (
                        <span className="flex max-w-64 items-start gap-1 text-left text-xs text-critical-ink">
                          <XCircle className="mt-px size-3.5 shrink-0 text-critical" aria-hidden />
                          {resend.error.message}
                        </span>
                      ) : null}
                    </div>
                  )}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      {mutationError && (
        <div className="px-4 pt-3">
          <ErrorBox error={mutationError} />
        </div>
      )}
      {canAdmin && (
        <form
          className="flex flex-wrap items-end gap-3 px-4 py-4"
          onSubmit={(e) => {
            e.preventDefault()
            invite.mutate()
          }}
        >
          <div className="w-full max-w-xs">
            <Field label="Invite by email">
              <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" required />
            </Field>
          </div>
          <Field label="Role">
            <Select value={role} onChange={(e) => setRole(e.target.value as Role)} title={roleHelp[role]}>
              <option value="viewer">viewer</option>
              <option value="admin">admin</option>
              {isOwner && <option value="owner">owner</option>}
            </Select>
          </Field>
          <Button type="submit" variant="primary" loading={invite.isPending}>
            Invite
          </Button>
          <p className="w-full text-xs text-ink-3">{roleHelp[role]}</p>
          {invite.error && <ErrorBox error={invite.error} />}
        </form>
      )}
    </Card>
  )
}

/** FromGroup marks memberships granted by a group mapping. */
function FromGroup() {
  return (
    <span
      className="mt-1 flex items-center gap-1 text-xs text-ink-3"
      title="Granted by a group mapping: it follows the user's identity provider groups and cannot be edited here."
    >
      <Users className="size-3.5" aria-hidden />
      from group
    </span>
  )
}

function GroupMappings() {
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const data = useQuery({
    queryKey: ['group-mappings', orgId],
    queryFn: () => api.get<GroupMapping[]>(`${base}/group-mappings`),
  })
  // Mappings change memberships, so both lists are refreshed.
  const invalidate = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ['group-mappings', orgId] }),
      qc.invalidateQueries({ queryKey: ['members', orgId] }),
    ])
  const [group, setGroup] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const add = useMutation({
    mutationFn: (input: GroupMappingInput) => api.post(`${base}/group-mappings`, input),
    onSuccess: () => {
      setGroup('')
      void invalidate()
    },
  })
  const changeRole = useMutation({
    mutationFn: (v: { id: string; role: Role }) => api.patch(`${base}/group-mappings/${v.id}`, { role: v.role }),
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/group-mappings/${id}`),
    onSettled: invalidate,
  })
  const mutationError = changeRole.error ?? remove.error

  return (
    <Card>
      <CardHeader
        title="Group mappings"
        description="Members of these identity provider groups join with the mapped role when they sign in, and leave when they leave the group. The highest role wins."
      />
      {data.isPending ? (
        <Spinner />
      ) : data.error ? (
        <div className="p-4">
          <ErrorBox error={data.error} />
        </div>
      ) : data.data.length === 0 ? (
        <EmptyState icon={<Users className="size-8" />} title="No group mappings">
          {isOwner
            ? 'Map a group name or id from your identity provider to a role to manage access centrally.'
            : 'Owners can map identity provider groups to roles to manage access centrally.'}
        </EmptyState>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Group</Th>
              <Th>Role</Th>
              <Th>Added</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {data.data.map((m) => (
              <tr key={m.id}>
                <Td className="font-mono text-xs break-all">{m.group}</Td>
                <Td>
                  {isOwner ? (
                    <Select
                      value={m.role}
                      onChange={(e) => changeRole.mutate({ id: m.id, role: e.target.value as Role })}
                      aria-label={`Role of group ${m.group}`}
                    >
                      <option value="viewer">viewer</option>
                      <option value="admin">admin</option>
                      <option value="owner">owner</option>
                    </Select>
                  ) : (
                    <Badge>{m.role}</Badge>
                  )}
                </Td>
                <Td className="text-ink-2">{fmtDate(m.created_at)}</Td>
                <Td className="text-right">
                  {isOwner && (
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={`Delete mapping for ${m.group}`}
                      onClick={() =>
                        confirm(`Delete the mapping for ${m.group}? Members who joined through it lose access.`) && remove.mutate(m.id)
                      }
                    >
                      <Trash2 className="size-4" />
                    </Button>
                  )}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
      {mutationError && (
        <div className="px-4 pt-3">
          <ErrorBox error={mutationError} />
        </div>
      )}
      {isOwner && (
        <form
          className="flex flex-wrap items-end gap-3 px-4 py-4"
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate({ group: group.trim(), role })
          }}
        >
          <div className="w-full max-w-xs">
            <Field label="Group">
              <Input value={group} onChange={(e) => setGroup(e.target.value)} placeholder="dmarc-admins" required maxLength={256} />
            </Field>
          </div>
          <Field label="Role">
            <Select value={role} onChange={(e) => setRole(e.target.value as Role)} title={roleHelp[role]}>
              <option value="viewer">viewer</option>
              <option value="admin">admin</option>
              <option value="owner">owner</option>
            </Select>
          </Field>
          <Button type="submit" variant="primary" loading={add.isPending}>
            Add mapping
          </Button>
          <p className="w-full text-xs text-ink-3">
            Use the group name or id exactly as your identity provider sends it (Entra ID sends group object ids). {roleHelp[role]}.
          </p>
          {add.error && <ErrorBox error={add.error} />}
        </form>
      )}
    </Card>
  )
}

function DangerZone() {
  const { org, base } = useOrg()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const del = useMutation({
    mutationFn: () => api.delete(base),
    onSuccess: async () => {
      localStorage.removeItem('rualens.org')
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate('/')
    },
  })
  return (
    <Card>
      <CardHeader title="Delete organization" description="Permanently deletes all domains, sources and reports." />
      <div className="px-4 py-4">
        <Button
          variant="danger"
          loading={del.isPending}
          onClick={() => {
            if (prompt(`Type "${org?.name}" to delete this organization.`) === org?.name) del.mutate()
          }}
        >
          Delete organization
        </Button>
        {del.error && <ErrorBox error={del.error} />}
      </div>
    </Card>
  )
}

function LeaveOrg() {
  const { base } = useOrg()
  const me = useMe()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const leave = useMutation({
    mutationFn: () => api.delete(`${base}/members/${me.data!.user.id}`),
    onSuccess: async () => {
      localStorage.removeItem('rualens.org')
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate('/')
    },
  })
  return (
    <Card>
      <CardHeader title="Leave organization" />
      <div className="px-4 py-4">
        <Button variant="danger" loading={leave.isPending} onClick={() => confirm('Leave this organization?') && leave.mutate()}>
          Leave
        </Button>
        {leave.error && <ErrorBox error={leave.error} />}
      </div>
    </Card>
  )
}
