import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { api } from '../lib/api'
import { fmtDate, fmtRelative } from '../lib/format'
import { useOrg } from '../lib/hooks'
import type { APIToken, APITokenCreated } from '../lib/types'
import { CopyButton } from './CopyButton'
import { RoleChip, RoleChoice } from './settings/Roles'
import { Badge, Button, Card, CardHeader, EmptyState, ErrorBox, Field, Input, Modal, Select, Spinner, Table, Td, Th } from './ui'

const docsURL = 'https://github.com/rualens/rualens/blob/main/docs/api-tokens.md'

const expiryPresets = [
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
  { value: '365', label: '1 year' },
  { value: '', label: 'Never' },
  { value: 'custom', label: 'Custom date…' },
]

/** curl is an example request with a token, to the organization's domains. */
const curl = (orgId: string, token: string) =>
  `curl -H "Authorization: Bearer ${token}" \\\n  ${location.origin}/api/v1/orgs/${orgId}/domains`

/** APITokens lists the organization's API tokens and creates and revokes them; for admins and owners. */
export function APITokens() {
  const { orgId, base } = useOrg()
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['api-tokens', orgId], queryFn: () => api.get<APIToken[]>(`${base}/api-tokens`) })
  const revoke = useMutation({
    mutationFn: (id: string) => api.delete(`${base}/api-tokens/${id}`),
    onSuccess: () => toast.success('Token revoked'),
    onSettled: () => qc.invalidateQueries({ queryKey: ['api-tokens', orgId] }),
  })
  const [creating, setCreating] = useState(false)
  const [now] = useState(() => Date.now())
  return (
    <Card>
      <CardHeader
        title="API tokens"
        description={
          <>
            Let scripts and other tools call the API of this organization.{' '}
            <a href={docsURL} target="_blank" rel="noreferrer" className="text-ink underline decoration-line-strong underline-offset-2 hover:decoration-current">
              How to use them
            </a>
          </>
        }
        actions={
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus className="size-4" aria-hidden /> Create token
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
        <EmptyState icon={<KeyRound className="size-8" />} title="No API tokens" />
      ) : (
        <Table>
          <thead>
            <tr>
              <Th>Name</Th>
              <Th>Role</Th>
              <Th>Created</Th>
              <Th>Expires</Th>
              <Th>Last used</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {tokens.data.map((t) => {
              const expired = !!t.expires_at && Date.parse(t.expires_at) <= now
              return (
                <tr key={t.id}>
                  <Td>
                    <div className="font-medium">{t.name}</div>
                    <div className="font-mono text-xs text-ink-3">rl_{t.prefix}_…</div>
                  </Td>
                  <Td>
                    <RoleChip role={t.role} />
                  </Td>
                  <Td>
                    <div>{fmtDate(t.created_at)}</div>
                    {t.created_by_email && <div className="text-xs text-ink-3">{t.created_by_email}</div>}
                  </Td>
                  <Td className="whitespace-nowrap">
                    {expired ? <Badge tone="warning">Expired</Badge> : t.expires_at ? fmtDate(t.expires_at) : 'Never'}
                  </Td>
                  <Td className="whitespace-nowrap text-ink-2">{t.last_used_at ? fmtRelative(t.last_used_at) : 'Never'}</Td>
                  <Td className="text-right">
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={`Revoke ${t.name}`}
                      onClick={() =>
                        confirm(`Revoke the token ${t.name}? Scripts using it get 401 errors right away. This cannot be undone.`) &&
                        revoke.mutate(t.id)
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
      <Modal open onClose={onClose} title="Token created" footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
        <div className="space-y-3 text-sm">
          <p className="flex items-start gap-2">
            <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
            Copy the token now: it is not shown again.
          </p>
          <div className="flex items-center gap-2">
            <Input readOnly value={value} className="w-full font-mono text-xs" onFocus={(e) => e.target.select()} aria-label="Token" />
            <CopyButton text={value} />
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs text-ink-3">Send it as a bearer token, for example:</span>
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
      title="Create API token"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" type="submit" form="create-token" loading={create.isPending}>
            Create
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
        <Field label="Name" hint="What uses the token, e.g. Nightly export.">
          <Input value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} className="w-full" />
        </Field>
        <div className="space-y-1.5">
          <span className="text-sm font-medium">Role</span>
          <RoleChoice value={role} roles={['viewer', 'admin']} onChange={(r) => setRole(r as APIToken['role'])} />
          <p className="text-xs text-ink-3">Tokens cannot be owners, and cannot manage members, invitations, tokens or the organization itself.</p>
        </div>
        <Field label="Expires">
          <Select value={expiry} onChange={(e) => setExpiry(e.target.value)} className="w-full">
            {expiryPresets.map((p) => (
              <option key={p.value} value={p.value}>
                {p.label}
              </option>
            ))}
          </Select>
        </Field>
        {expiry === 'custom' && (
          <Field label="Expiry date">
            <Input type="date" value={date} min={tomorrow} onChange={(e) => setDate(e.target.value)} required className="w-full" />
          </Field>
        )}
        {create.error && <ErrorBox error={create.error} />}
      </form>
    </Modal>
  )
}
