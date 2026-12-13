import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ellipsis, Plus, Trash2, Users } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../../lib/confirm'
import { api } from '../../lib/api'
import { fmtDate } from '../../lib/format'
import { useOrg } from '../../lib/hooks'
import type { GroupMapping, Role } from '../../lib/types'
import { APITokens } from '../APITokens'
import { Button, Card, CardHeader, DocsLink, Dropdown, EmptyState, ErrorBox, Field, Input, MenuItem, MenuSeparator, Modal, Spinner } from '../ui'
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
  const { t } = useTranslation()
  const { orgId, base, isOwner } = useOrg()
  const qc = useQueryClient()
  const data = useQuery({ queryKey: ['group-mappings', orgId], queryFn: () => api.get<GroupMapping[]>(`${base}/group-mappings`) })
  // Mappings change memberships, so both lists are refreshed.
  const invalidate = () =>
    Promise.all([qc.invalidateQueries({ queryKey: ['group-mappings', orgId] }), qc.invalidateQueries({ queryKey: ['members', orgId] })])
  const changeRole = useMutation({
    mutationFn: (v: { id: string; role: Role }) => api.patch(`${base}/group-mappings/${v.id}`, { role: v.role }),
    onSuccess: () => toast.success(t('mappings.updated')),
    onError: (e) => toast.error(e.message),
    onSettled: invalidate,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/group-mappings/${id}`),
    onSuccess: () => toast.success(t('mappings.removed')),
    onSettled: invalidate,
  })
  const confirm = useConfirm()
  const [adding, setAdding] = useState(false)

  return (
    <Card>
      <CardHeader
        title={t('mappings.title')}
        description={
          <>
            {t('mappings.description')}{' '}
            <DocsLink path="/install/sign-in/#roles-from-groups">{t('mappings.docs')}</DocsLink>
          </>
        }
        actions={
          isOwner && (
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus className="size-3.5" aria-hidden /> {t('mappings.add')}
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
        <EmptyState icon={<Users className="size-8" />} title={t('mappings.empty')}>
          {isOwner ? t('mappings.emptyOwner') : t('mappings.emptyOther')}
        </EmptyState>
      ) : (
        <ul className="divide-y divide-line border-t border-line">
          {data.data.map((m) => (
            <li key={m.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
              <span className="min-w-0 flex-1 basis-60 font-mono text-xs break-all">{m.group}</span>
              <RoleChip role={m.role} />
              <span className="text-xs whitespace-nowrap text-ink-3">{t('mappings.added', { date: fmtDate(m.created_at) })}</span>
              <div className="ml-auto w-8">
                {isOwner && (
                  <Dropdown
                    label={t('mappings.actions', { group: m.group })}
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
                            confirm({
                              title: t('confirm.title.removeMapping'),
                              message: t('mappings.removeConfirm', { group: m.group }),
                              confirmLabel: t('confirm.remove'),
                              action: () => remove.mutateAsync(m.id),
                            })
                          }}
                        >
                          {t('mappings.remove')}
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
  const { t } = useTranslation()
  const { base } = useOrg()
  const [group, setGroup] = useState('')
  const [role, setRole] = useState<Role>('viewer')
  const add = useMutation({
    mutationFn: () => api.post(`${base}/group-mappings`, { group: group.trim(), role }),
    onSuccess: () => {
      onAdded()
      toast.success(t('mappings.addedToast'))
      onClose()
    },
  })
  return (
    <Modal
      open
      onClose={onClose}
      wide="lg"
      title={t('mappings.addTitle')}
      description={t('mappings.addHelp')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" type="submit" form="mapping-form" loading={add.isPending}>
            {t('mappings.add')}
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
        <Field label={t('mappings.group')} hint={t('mappings.groupHint')}>
          <Input value={group} onChange={(e) => setGroup(e.target.value)} placeholder={'dmarc-admins'} required maxLength={256} className="font-mono" autoFocus />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">{t('roles.role')}</span>
          <RoleChoice value={role} roles={allRoles} onChange={setRole} />
        </div>
        {add.error && <ErrorBox error={add.error} />}
      </form>
    </Modal>
  )
}
