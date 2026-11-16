import { useMutation, useQueryClient } from '@tanstack/react-query'
import { LogOut, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

import { api } from '../../lib/api'
import { useMe, useOrg } from '../../lib/hooks'
import { Button, Card, CardHeader, ErrorBox, Field, Input, Modal } from '../ui'

/** useLeave returns to the start page after the organization is deleted or left. */
function useLeave(done: string) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  return async () => {
    localStorage.removeItem('rualens.org')
    await qc.invalidateQueries({ queryKey: ['me'] })
    toast.success(done)
    navigate('/')
  }
}

/** Danger deletes the organization, for owners, or leaves it, for the other members. */
export function Danger() {
  const { isOwner } = useOrg()
  return isOwner ? <DeleteOrg /> : <LeaveOrg />
}

function DeleteOrg() {
  const { org, base } = useOrg()
  const [open, setOpen] = useState(false)
  const [typed, setTyped] = useState('')
  const leave = useLeave(`${org?.name} deleted`)
  const del = useMutation({ mutationFn: () => api.delete(base), onSuccess: leave })
  const close = () => {
    setOpen(false)
    setTyped('')
  }
  return (
    <Card className="ring-1 ring-critical/30">
      <CardHeader title="Delete organization" description="Permanently deletes every domain, source, report, alert, member and setting of this organization." />
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 pb-5">
        <p className="max-w-xl text-sm text-ink-2">
          Mailboxes stop being read, API tokens stop working and members lose access right away. This cannot be undone; download
          what you need to keep first.
        </p>
        <Button variant="danger" onClick={() => setOpen(true)}>
          <Trash2 className="size-4" aria-hidden /> Delete organization
        </Button>
      </div>
      {open && (
        <Modal
          open
          onClose={close}
          title={`Delete ${org?.name}?`}
          description="Everything in the organization is deleted for good."
          footer={
            <>
              <Button variant="ghost" onClick={close}>
                Cancel
              </Button>
              <Button variant="danger" type="submit" form="delete-org" loading={del.isPending} disabled={typed !== org?.name}>
                Delete organization
              </Button>
            </>
          }
        >
          <form
            id="delete-org"
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault()
              if (typed === org?.name) del.mutate()
            }}
          >
            <Field label={<>Type <b className="font-mono">{org?.name}</b> to confirm</>}>
              <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} autoFocus />
            </Field>
            {del.error && <ErrorBox error={del.error} />}
          </form>
        </Modal>
      )}
    </Card>
  )
}

function LeaveOrg() {
  const { org, base } = useOrg()
  const me = useMe()
  const leave = useLeave(`You left ${org?.name}`)
  const del = useMutation({ mutationFn: () => api.delete(`${base}/members/${me.data!.user.id}`), onSuccess: leave })
  return (
    <Card>
      <CardHeader title="Leave organization" description="You lose access right away. An admin or owner can invite you again." />
      <div className="px-5 pb-5">
        <Button
          variant="danger"
          loading={del.isPending}
          onClick={() => confirm(`Leave ${org?.name}? You lose access to its domains and reports right away.`) && del.mutate()}
        >
          <LogOut className="size-4" aria-hidden /> Leave organization
        </Button>
        {del.error && <div className="mt-3"><ErrorBox error={del.error} /></div>}
      </div>
    </Card>
  )
}
