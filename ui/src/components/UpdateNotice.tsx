import clsx from 'clsx'
import { X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { useMe, useOrg } from '../lib/hooks'
import { useInstanceUpdate } from '../lib/instanceHealth'
import type { InstanceUpdate } from '../lib/types'
import { hideNotice, levelClass, noticeHidden, updateLevel } from '../lib/updates'
import { changelogUrl } from '../lib/version'
import { SeverityChip, UpdateIcon } from './UpdateSeverity'

/**
 * UpdateNotice tells instance administrators that a newer release exists. A regular notice is dismissed for good,
 * per release; one that fixes vulnerabilities is hidden for a day at most, until the instance is updated.
 */
export function UpdateNotice() {
  const me = useMe()
  const admin = !!me.data?.instance_admin
  const update = useInstanceUpdate(admin)
  const [, setHidden] = useState(0)
  if (!admin || !update.data?.available || noticeHidden(update.data)) return null
  const u = update.data
  return (
    <Notice
      update={u}
      onHide={() => {
        hideNotice(u)
        setHidden((n) => n + 1)
      }}
    />
  )
}

function Notice({ update: u, onHide }: { update: InstanceUpdate; onHide: () => void }) {
  const { t } = useTranslation()
  const { orgId } = useOrg()
  const level = updateLevel(u.severity)
  const latest = u.latest!
  const security = u.severity !== null
  return (
    <div role={security ? 'alert' : 'status'} className={clsx('mb-4 flex items-start gap-2.5 rounded-lg px-4 py-3 text-sm', security ? levelClass[level] : 'bg-surface')}>
      {!security && <UpdateIcon level={level} className="mt-0.5 size-4 shrink-0 text-accent" />}
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
        {security && <SeverityChip level={level} className="bg-surface" />}
        <p className="min-w-0">
          {security
            ? t('update.securityAvailable', { latest: latest.version, current: u.current })
            : t('update.available', { latest: latest.version, current: u.current })}{' '}
          <a href={changelogUrl(latest.version)} target="_blank" rel="noreferrer noopener" className="font-medium underline underline-offset-2">
            {t('update.notes')}
            <span className="sr-only"> ({t('common.newTab')})</span>
          </a>
          {u.releases.length > 1 && (
            <>
              {' · '}
              <Link to={`/o/${orgId}/instance/status#updates`} className="font-medium underline underline-offset-2">
                {t('update.allReleases', { count: u.releases.length })}
              </Link>
            </>
          )}
        </p>
      </div>
      <button
        type="button"
        onClick={onHide}
        aria-label={security ? t('update.hideDay') : t('update.dismiss')}
        title={security ? t('update.hideDay') : undefined}
        className="grid size-6 shrink-0 place-items-center rounded opacity-70 hover:bg-surface-2 hover:opacity-100"
      >
        <X className="size-4" aria-hidden />
      </button>
    </div>
  )
}
