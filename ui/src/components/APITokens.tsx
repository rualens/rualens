import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'

import { useConfirm } from '../lib/confirm'
import { api } from '../lib/api'
import { fmtDate, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import i18n from '../lib/i18n'
import { retentionLabel } from '../lib/retention'
import type { APIToken, APITokenCreated } from '../lib/types'
import { CopyButton } from './CopyButton'
import { RoleChip, RoleChoice } from './settings/Roles'
import { Badge, Button, Card, CardHeader, DocsLink, EmptyState, ErrorBox, Field, Input, Modal, Select, Spinner, Table, Td, Th } from './ui'

/** Tokens expiring within this many days get a badge in the list. */
const expiringDays = 14

const expiryPresets = [
  { value: '30', label: () => retentionLabel(30) },
  { value: '90', label: () => retentionLabel(90) },
  { value: '365', label: () => retentionLabel(365) },
  { value: '', label: () => i18n.t('alertsPage.ev.never') },
  { value: 'custom', label: () => i18n.t('tokens.customDate') },
]

/** curl is an example request with a token, to the organization's domains. */
const curl = (orgId: string, token: string) =>
  `curl -H "Authorization: Bearer ${token}" \\\n  ${location.origin}/api/v1/orgs/${orgId}/domains`

/** APITokens lists the organization's API tokens and creates and revokes them; for admins and owners. */
export function APITokens() {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['api-tokens', orgId], queryFn: () => api.get<APIToken[]>(`${base}/api-tokens`) })
  const confirm = useConfirm()
  const revoke = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/api-tokens/${id}`),
    onSuccess: () => toast.success(t('tokens.revoked')),
    onSettled: () => qc.invalidateQueries({ queryKey: ['api-tokens', orgId] }),
  })
  const [creating, setCreating] = useState(false)
  const [now] = useState(() => Date.now())
  return (
    <Card>
      <CardHeader
        title={t('tokens.title')}
        description={
          <>
            {t('tokens.description')}{' '}
            <DocsLink path="/api/tokens/">{t('tokens.howTo')}</DocsLink>
          </>
        }
        actions={
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus className="size-4" aria-hidden /> {t('tokens.create')}
          </Button>
        }
      />
      {tokens.isPending ? (
        <Spinner />
      ) : tokens.error ? (
        <div className="p-4">
          <ErrorBox error={tokens.error} />
        </div>
      ) : tokens.data.length === 0 ? (
        <EmptyState icon={<KeyRound className="size-8" />} title={t('tokens.empty')} />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>{t('domains.name')}</Th>
              <Th>{t('roles.role')}</Th>
              <Th>{t('tokens.created')}</Th>
              <Th>{t('tokens.expires')}</Th>
              <Th>{t('tokens.lastUsed')}</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {tokens.data.map((tok) => {
              const expired = !!tok.expires_at && Date.parse(tok.expires_at) <= now
              // Tokens that stop working within two weeks are marked.
              const daysLeft = tok.expires_at ? Math.ceil((Date.parse(tok.expires_at) - now) / 864e5) : Infinity
              return (
                <tr key={tok.id}>
                  <Td>
                    <div className="font-medium">{tok.name}</div>
                    <div className="font-mono text-xs text-ink-3">rl_{tok.prefix}_…</div>
                  </Td>
                  <Td>
                    <RoleChip role={tok.role} />
                  </Td>
                  <Td>
                    <div>{fmtDate(tok.created_at)}</div>
                    {tok.created_by_email && <div className="text-xs text-ink-3">{tok.created_by_email}</div>}
                  </Td>
                  <Td className="whitespace-nowrap">
                    {expired ? (
                      <Badge tone="warning">{t('members.expired')}</Badge>
                    ) : tok.expires_at ? (
                      <div className="flex items-center gap-2">
                        {fmtDate(tok.expires_at)}
                        {daysLeft <= expiringDays && <Badge tone="notice">{t('tokens.expiresIn', { count: daysLeft })}</Badge>}
                      </div>
                    ) : (
                      t('alertsPage.ev.never')
                    )}
                  </Td>
                  <Td className="whitespace-nowrap text-ink-2">{tok.last_used_at ? fmtRelative(tok.last_used_at) : t('alertsPage.ev.never')}</Td>
                  <Td className="text-right">
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={t('tokens.revokeName', { name: tok.name })}
                      onClick={() =>
                        confirm({
                          title: t('confirm.title.revokeToken'),
                          message: t('tokens.revokeConfirm', { name: tok.name }),
                          confirmLabel: t('confirm.revoke'),
                          action: () => revoke.mutateAsync(tok.id),
                        })
                      }
                    >
                      <Trash2 className="size-4" aria-hidden />
                    </Button>
                  </Td>
                </tr>
              )
            })}
          </tbody>
        </Table>
      )}
      {revoke.error && (
        <div className="p-4">
          <ErrorBox error={revoke.error} />
        </div>
      )}
      {creating && <CreateToken onClose={() => setCreating(false)} />}
    </Card>
  )
}

function CreateToken({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [role, setRole] = useState<APIToken['role']>('viewer')
  const [expiry, setExpiry] = useState('90')
  const [date, setDate] = useState('')
  // Expiry dates start at midnight UTC, so the earliest is tomorrow.
  const [tomorrow] = useState(() => new Date(Date.now() + 864e5).toISOString().slice(0, 10))
  const create = useMutation({
    mutationFn: () => {
      let expires_at: string | null = null
      if (expiry === 'custom') expires_at = new Date(`${date}T00:00:00Z`).toISOString()
      else if (expiry) expires_at = new Date(Date.now() + Number(expiry) * 864e5).toISOString()
      return api.post<APITokenCreated>(`${base}/api-tokens`, { name: name.trim(), role, expires_at })
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['api-tokens', orgId] }),
  })

  if (create.data) {
    const value = create.data.token
    return (
      <Modal
        open
        onClose={onClose}
        title={t('tokens.createdTitle')}
        footer={
          <Button variant="primary" onClick={onClose}>
            {t('notif.done')}
          </Button>
        }
      >
        <div className="space-y-3 text-sm">
          <p className="flex items-start gap-2">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
            {t('tokens.copyNow')}
          </p>
          <div className="flex items-center gap-2">
            <Input readOnly value={value} className="w-full font-mono text-xs" onFocus={(e) => e.target.select()} aria-label={t('tokens.token')} />
            <CopyButton text={value} />
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-ink-3">{t('tokens.bearer')}</span>
              <CopyButton text={curl(orgId, value)} />
            </div>
            <pre className="overflow-x-auto rounded-md bg-surface-2 p-3 font-mono text-xs whitespace-pre">{curl(orgId, `${value.slice(0, 16)}…`)}</pre>
          </div>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={t('tokens.createTitle')}
      footer={
        <>
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" type="submit" form="create-token" loading={create.isPending}>
            {t('tokens.createShort')}
          </Button>
        </>
      }
    >
      <form
        id="create-token"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate()
        }}
      >
        <Field label={t('domains.name')} hint={t('tokens.nameHint')}>
          <Input value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} className="w-full" />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">{t('roles.role')}</span>
          <RoleChoice value={role} roles={['viewer', 'admin']} onChange={(r) => setRole(r as APIToken['role'])} />
          <p className="text-xs text-ink-3">{t('tokens.roleHelp')}</p>
        </div>
        <Field label={t('tokens.expires')}>
          <Select value={expiry} onChange={(e) => setExpiry(e.target.value)} className="w-full">
            {expiryPresets.map((p) => (
              <option key={p.value} value={p.value}>
                {p.label()}
              </option>
            ))}
          </Select>
        </Field>
        {expiry === 'custom' && (
          <Field label={t('tokens.expiryDate')}>
            <Input type="date" value={date} min={tomorrow} onChange={(e) => setDate(e.target.value)} required className="w-full" />
          </Field>
        )}
        {create.error && <ErrorBox error={create.error} />}
      </form>
    </Modal>
  )
}
