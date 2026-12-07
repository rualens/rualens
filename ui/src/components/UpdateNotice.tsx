import { ArrowUpCircle, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useMe } from '../lib/hooks'
import { useInstanceUpdate } from '../lib/instanceHealth'
import type { InstanceUpdate } from '../lib/types'
import { changelogUrl } from '../lib/version'

/** dismissedKey holds the release whose notice was dismissed, so the next one shows again. */
const dismissedKey = 'rualens.update-dismissed'

/** UpdateNotice tells instance administrators that a newer release exists, until they dismiss it. */
export function UpdateNotice() {
  const me = useMe()
  const admin = !!me.data?.instance_admin
  const update = useInstanceUpdate(admin)
  const [dismissed, setDismissed] = useState(() => localStorage.getItem(dismissedKey))
  const latest = update.data?.latest
  if (!admin || !update.data?.available || !latest || dismissed === latest.version) return null
  const dismiss = () => {
    localStorage.setItem(dismissedKey, latest.version)
    setDismissed(latest.version)
  }
  return <Notice current={update.data.current} latest={latest} onDismiss={dismiss} />
}

function Notice({ current, latest, onDismiss }: { current: string; latest: NonNullable<InstanceUpdate['latest']>; onDismiss: () => void }) {
  const { t } = useTranslation()
  return (
    <div role="status" className="mb-4 flex items-start gap-2.5 rounded-lg bg-surface px-4 py-3 text-sm">
      <ArrowUpCircle className="mt-0.5 size-4 shrink-0 text-accent" aria-hidden />
      <p className="min-w-0 flex-1">
        {t('update.available', { latest: latest.version, current })}{' '}
        <a href={changelogUrl(latest.version)} target="_blank" rel="noreferrer noopener" className="font-medium underline underline-offset-2">
          {t('update.notes')}
          <span className="sr-only"> ({t('common.newTab')})</span>
        </a>
      </p>
      <button
        type="button"
        onClick={onDismiss}
        aria-label={t('update.dismiss')}
        className="grid size-6 shrink-0 place-items-center rounded text-ink-3 hover:bg-surface-2 hover:text-ink"
      >
        <X className="size-4" aria-hidden />
      </button>
    </div>
  )
}
