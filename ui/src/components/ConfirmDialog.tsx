import { useCallback, useId, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmContext, type ConfirmOptions } from '../lib/confirm'
import { useOnNavigate } from '../lib/navigation'
import { Button, ErrorBox } from './ui'
import { ButtonBase } from './ui/button'
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader } from './ui/dialog'

/**
 * ConfirmProvider renders the confirmation dialog that useConfirm opens. Focus starts on cancel,
 * Enter confirms and Escape cancels; the dialog stays open while the action runs.
 */
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const [request, setRequest] = useState<ConfirmOptions | null>(null)
  const [open, setOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const cancelRef = useRef<HTMLButtonElement>(null)
  const messageId = useId()

  const ask = useCallback((options: ConfirmOptions) => {
    setRequest(options)
    setError(null)
    setPending(false)
    setOpen(true)
  }, [])
  const close = () => {
    if (!pending) setOpen(false)
  }
  const run = async () => {
    if (!request || pending) return
    setPending(true)
    setError(null)
    try {
      await request.action()
      setOpen(false)
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }
  useOnNavigate(() => open && close())

  return (
    <ConfirmContext value={ask}>
      {children}
      <Dialog open={open} onOpenChange={(o) => !o && close()}>
        {request && (
          <DialogContent
            role="alertdialog"
            aria-describedby={messageId}
            onOpenAutoFocus={(e) => {
              e.preventDefault()
              cancelRef.current?.focus()
            }}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
              e.preventDefault()
              void run()
            }}
          >
            <DialogHeader title={request.title} />
            <DialogBody className="space-y-3">
              <p id={messageId} className="text-sm text-ink-2">{request.message}</p>
              {error != null && <ErrorBox error={error} />}
            </DialogBody>
            <DialogFooter>
              <ButtonBase ref={cancelRef} variant="ghost" onClick={close} disabled={pending}>
                {t('common.cancel')}
              </ButtonBase>
              <Button variant={request.tone === 'primary' ? 'primary' : 'destructive'} loading={pending} onClick={() => void run()}>
                {request.confirmLabel}
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>
    </ConfirmContext>
  )
}
