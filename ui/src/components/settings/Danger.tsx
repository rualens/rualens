import { useMutation, useQueryClient } from '@tanstack/react-query'
import { LogOut, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useConfirm } from '../../lib/confirm'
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
  const { t } = useTranslation()
  const { org, base } = useOrg()
  const [open, setOpen] = useState(false)
  const [typed, setTyped] = useState('')
  const leave = useLeave(t('settings.danger.deleted', { name: org?.name }))
  const del = useMutation({ mutationFn: () => api.delete(base), onSuccess: leave })
  const close = () => {
    setOpen(false)
    setTyped('')
  }
  return (
    <Card className="ring-1 ring-critical/30">
      <CardHeader title={t('settings.danger.delete')} description={t('settings.danger.deleteHelp')} />
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 pb-5">
        <p className="max-w-xl text-sm text-ink-2">{t('settings.danger.deleteWarning')}</p>
        <Button variant="danger" onClick={() => setOpen(true)}>
          <Trash2 className="size-4" aria-hidden /> {t('settings.danger.delete')}
        </Button>
      </div>
      {open && (
        <Modal
          open
          onClose={close}
          title={t('settings.danger.deleteTitle', { name: org?.name })}
          description={t('settings.danger.deleteForGood')}
          footer={
            <>
              <Button variant="ghost" onClick={close}>
                {t('common.cancel')}
              </Button>
              <Button variant="danger" type="submit" form="delete-org" loading={del.isPending} disabled={typed !== org?.name}>
                {t('settings.danger.delete')}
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
            <Field
              label={
                <>
                  {t('settings.danger.typeName')} <b className="font-mono">{org?.name}</b>
                </>
              }
            >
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
  const { t } = useTranslation()
  const { org, base } = useOrg()
  const me = useMe()
  const leave = useLeave(t('settings.danger.left', { name: org?.name }))
  const del = useMutation({ mutationFn: () => api.delete(`${base}/members/${me.data!.user.id}`), onSuccess: leave })
  const confirm = useConfirm()
  return (
    <Card>
      <CardHeader title={t('settings.danger.leave')} description={t('settings.danger.leaveHelp')} />
      <div className="px-5 pb-5">
        <Button
          variant="danger"
          loading={del.isPending}
          onClick={() =>
            confirm({
              title: t('confirm.title.leaveOrg'),
              message: t('settings.danger.leaveConfirm', { name: org?.name }),
              confirmLabel: t('confirm.leave'),
              action: () => del.mutateAsync(),
            })
          }
        >
          <LogOut className="size-4" aria-hidden /> {t('settings.danger.leave')}
        </Button>
      </div>
    </Card>
  )
}
