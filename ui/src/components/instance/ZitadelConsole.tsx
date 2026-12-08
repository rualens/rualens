import { AlertTriangle, Check, ExternalLink, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useMe } from '../../lib/hooks'
import { msg, type MessageKey } from '../../lib/i18n'
import { Button, Card, CardHeader, Modal } from '../ui'

const safe: MessageKey[] = [
  msg('instance.console.safe.users'),
  msg('instance.console.safe.passwords'),
  msg('instance.console.safe.policies'),
]

const untouchable: MessageKey[] = [
  msg('instance.console.avoid.project'),
  msg('instance.console.avoid.loginClient'),
  msg('instance.console.avoid.domain'),
  msg('instance.console.avoid.admin'),
  msg('instance.console.avoid.managed'),
]

/**
 * ZitadelConsole links the administrator of the bundled Zitadel to its console, after a warning about what can be
 * changed there safely. The API gives the address only to that user, and only with the bundled Zitadel.
 */
export function ZitadelConsole() {
  const { t } = useTranslation()
  const me = useMe()
  const [open, setOpen] = useState(false)
  const url = me.data?.zitadel_console_url
  if (!url) return null
  return (
    <Card>
      <CardHeader
        title={t('instance.console.title')}
        description={t('instance.console.description')}
        actions={
          <Button onClick={() => setOpen(true)}>
            <ExternalLink className="size-3.5" aria-hidden /> {t('instance.console.open')}
          </Button>
        }
      />
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        wide="lg"
        title={t('instance.console.warningTitle')}
        footer={
          <>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              onClick={() => {
                window.open(url, '_blank', 'noopener,noreferrer')
                setOpen(false)
              }}
            >
              <ExternalLink className="size-3.5" aria-hidden /> {t('instance.console.confirm')}
            </Button>
          </>
        }
      >
        <div className="space-y-4 text-sm">
          <p className="flex items-start gap-2 rounded-md bg-warning-soft p-3 text-warning-ink">
            <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span>{t('instance.console.warning')}</span>
          </p>
          <section>
            <h3 className="font-medium">{t('instance.console.safeTitle')}</h3>
            <ul className="mt-2 space-y-1.5">
              {safe.map((k) => (
                <li key={k} className="flex items-start gap-2 text-ink-2">
                  <Check className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
                  {t(k)}
                </li>
              ))}
            </ul>
          </section>
          <section>
            <h3 className="font-medium">{t('instance.console.avoidTitle')}</h3>
            <ul className="mt-2 space-y-1.5">
              {untouchable.map((k) => (
                <li key={k} className="flex items-start gap-2 text-ink-2">
                  <X className="mt-0.5 size-4 shrink-0 text-critical" aria-hidden />
                  {t(k)}
                </li>
              ))}
            </ul>
          </section>
          <p className="text-ink-3">{t('instance.console.adminOnly')}</p>
        </div>
      </Modal>
    </Card>
  )
}
