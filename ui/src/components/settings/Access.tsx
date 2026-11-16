import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Plus, Trash2, Users } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { useOrg } from '../../lib/hooks'
import type { GroupMapping, Role } from '../../lib/types'
import { APITokens } from '../APITokens'
import { Button, Card, CardHeader, Dropdown, EmptyState, ErrorBox, Field, Input, MenuItem, MenuSeparator, Modal, Spinner } from '../ui'
import { RoleChip, RoleChoice, RoleItems } from './Roles'

const allRoles: Role[] = ['viewer', 'admin', 'owner']

/** Access holds the identity provider group mappings and, for admins, the API tokens. */
export function Access() {
  const { canAdmin } = useOrg()
  return (
    <div className="space-y-4">
      <GroupMappings />
      {canAdmin && <APITokens />}
    </div>
  )
}

function GroupMappings() {
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const data = useQuery({ queryKey: ['group-mappings', orgId], queryFn: () => api.get<GroupMapping[]>(`${base}/group-mappings`) })
  // Mappings change memberships, so both lists are refreshed.
  const invalidate = () =>
    Promise.all([qc.invalidateQueries({ queryKey: ['group-mappings', orgId] }), qc.invalidateQueries({ queryKey: ['members', orgId] })])
  const changeRole = useMutation({
    mutationFn: (v: { id: string; role: Role }) => api.patch(`${base}/group-mappings/${v.id}`, { role: v.role }),
    onSuccess: () => toast.success('Mapping updated; members get the new role at their next sign-in'),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/group-mappings/${id}`),
    onSuccess: () => toast.success('Mapping removed'),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const [adding, setAdding] = useState(false)

  return (
    <Card>
      <CardHeader
        title="Group mappings"
        description="Members of these identity provider groups join with the mapped role when they sign in, and leave when they leave the group. The highest role wins."
        actions={
          isOwner && (
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus className="size-3.5" aria-hidden /> Add mapping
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
      ) : data.data.length === 0 ? (
        <EmptyState icon={<Users className="size-8" />} title="No group mappings">
          {isOwner
            ? 'Map a group from your identity provider to a role to manage access centrally.'
            : 'Owners can map identity provider groups to roles to manage access centrally.'}
        </EmptyState>
      ) : (
        <ul className="divide-y divide-line border-t border-line">
          {data.data.map((m) => (
            <li key={m.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
              <span className="min-w-0 flex-1 basis-60 font-mono text-xs break-all">{m.group}</span>
              <RoleChip role={m.role} />
              <span className="text-xs whitespace-nowrap text-ink-3">Added {fmtDate(m.created_at)}</span>
              <div className="ml-auto w-8">
                {isOwner && (
                  <Dropdown
                    label={`Actions for group ${m.group}`}
                    align="end"
                    triggerClassName="size-8 justify-center hover:bg-surface-2"
                    trigger={<Ellipsis className="size-4" aria-hidden />}
                  >
                    {(close) => (
                      <>
                        <RoleItems
                          current={m.role}
                          roles={allRoles}
                          onPick={(r) => {
                            close()
                            if (r !== m.role) changeRole.mutate({ id: m.id, role: r })
                          }}
                        />
                        <MenuSeparator />
                        <MenuItem
                          icon={<Trash2 />}
                          tone="danger"
                          onClick={() => {
                            close()
                            if (
                              confirm(
                                `Remove the mapping for ${m.group}? Members who joined through it lose access at their next sign-in, unless they were also invited directly.`,
                              )
                            )
                              remove.mutate(m.id)
                          }}
                        >
                          Remove mapping
                        </MenuItem>
                      </>
                    )}
                  </Dropdown>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
      {adding && <AddMapping onClose={() => setAdding(false)} onAdded={invalidate} />}
    </Card>
  )
}

function AddMapping({ onClose, onAdded }: { onClose: () => void; onAdded: () => void }) {
  const { base } = useOrg()
  const [group, setGroup] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const add = useMutation({
    mutationFn: () => api.post(`${base}/group-mappings`, { group: group.trim(), role }),
    onSuccess: () => {
      onAdded()
      toast.success('Mapping added')
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title="Add group mapping"
      description="Members of the group join with this role at their next sign-in."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" type="submit" form="mapping-form" loading={add.isPending}>
            Add mapping
          </Button>
        </>
      }
    >
      <form
        id="mapping-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <Field label="Group" hint="The value your identity provider sends in the groups claim. Entra ID sends the group object ID.">
          <Input value={group} onChange={(e) => setGroup(e.target.value)} placeholder="dmarc-admins" required maxLength={256} className="font-mono" autoFocus />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">Role</span>
          <RoleChoice value={role} roles={allRoles} onChange={setRole} />
        </div>
        {add.error && <ErrorBox error={add.error} />}
      </form>
    </Modal>
  )
}
