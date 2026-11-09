import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { useAuth } from 'react-oidc-context'
import { Link, useNavigate } from 'react-router'

import { Badge, Button, Card, CardHeader, ErrorBox, Field, Input, Spinner } from '../components/ui'
import { api } from '../lib/api'
import { useMe } from '../lib/hooks'
import type { OrgSummary } from '../lib/types'

/** Welcome lists the user's organizations and invitations and lets them create one. */
export default function WelcomePage() {
  const me = useMe()
  const auth = useAuth()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')

  const create = useMutation({
    mutationFn: () => api.post<OrgSummary>('/orgs', { name }),
    onSuccess: async (org) => {
      await qc.invalidateQueries({ queryKey: ['me'] })
      navigate(`/o/${org.id}/sources`)
    },
  })
  const resolve = useMutation({
    mutationFn: (v: { id: string; accept: boolean }) => api.post(`/invitations/${v.id}/${v.accept ? 'accept' : 'decline'}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me'] }),
  })

  if (me.isPending) return <Spinner />
  if (me.error) return <div className="mx-auto mt-[15vh] max-w-md px-4"><ErrorBox error={me.error} /></div>
  const { user, orgs, invitations, org_creation } = me.data

  return (
    <div className="mx-auto max-w-lg px-4 py-[10vh]">
      <div className="mb-8 flex items-center gap-2">
        <img src="/favicon.svg" alt="" className="size-8" />
        <span className="text-lg font-semibold">RuaLens</span>
      </div>
      <h1 className="text-xl font-semibold">Welcome{user.name ? `, ${user.name}` : ''}</h1>
      <p className="mt-1 text-sm text-ink-2">Signed in as {user.email}</p>

      <div className="mt-6 space-y-5">
        {invitations.length > 0 && (
          <Card>
            <CardHeader title="Invitations" />
            <ul>
              {invitations.map((i) => (
                <li key={i.id} className="flex items-center justify-between gap-3 border-b border-line px-4 py-3 last:border-0">
                  <div>
                    <p className="text-sm font-medium">{i.org_name}</p>
                    <Badge>{i.role}</Badge>
                  </div>
                  <div className="flex gap-2">
                    <Button size="sm" onClick={() => resolve.mutate({ id: i.id, accept: false })}>
                      Decline
                    </Button>
                    <Button size="sm" variant="primary" onClick={() => resolve.mutate({ id: i.id, accept: true })}>
                      Accept
                    </Button>
                  </div>
                </li>
              ))}
            </ul>
            {resolve.error && <div className="p-4"><ErrorBox error={resolve.error} /></div>}
          </Card>
        )}

        {orgs.length > 0 && (
          <Card>
            <CardHeader title="Your organizations" />
            <ul>
              {orgs.map((o) => (
                <li key={o.id} className="border-b border-line last:border-0">
                  <Link to={`/o/${o.id}`} className="flex items-center justify-between px-4 py-3 hover:bg-surface-2">
                    <span className="text-sm font-medium">{o.name}</span>
                    <span className="flex items-center gap-2 text-xs text-ink-3">
                      {o.role} <ChevronRight className="size-4" />
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </Card>
        )}

        {org_creation ? (
          <Card>
            <CardHeader
              title="Create an organization"
              description="Organizations hold domains, report sources and members."
            />
            <form
              className="space-y-3 px-4 py-4"
              onSubmit={(e) => {
                e.preventDefault()
                create.mutate()
              }}
            >
              <Field label="Name">
                <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Acme Inc." required maxLength={100} />
              </Field>
              <Button type="submit" variant="primary" loading={create.isPending}>
                Create organization
              </Button>
              {create.error && <ErrorBox error={create.error} />}
            </form>
          </Card>
        ) : (
          orgs.length === 0 &&
          invitations.length === 0 && (
            <p className="text-sm text-ink-2">
              You are not a member of any organization yet. Ask an administrator to invite {user.email}.
            </p>
          )
        )}
        <button className="text-sm text-ink-3 hover:text-ink" onClick={() => void auth.signoutRedirect()}>
          Sign out
        </button>
      </div>
    </div>
  )
}
