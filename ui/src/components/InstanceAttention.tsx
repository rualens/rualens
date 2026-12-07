import { useTranslation } from 'react-i18next'

import { useInstanceHealth } from '../lib/instanceHealth'
import { AttentionMark } from './ui'

/** InstanceAttention marks the way to the instance status when a process is down, a source fails or something needs updating. */
export function InstanceAttention({ className }: { className?: string }) {
  const { t } = useTranslation()
  const { problems, warnings } = useInstanceHealth()
  if (problems > 0) {
    return <AttentionMark tone="critical" label={t('instance.attention.problems', { count: problems })} className={className} />
  }
  if (warnings > 0) {
    return <AttentionMark tone="warning" label={t('instance.attention.warnings', { count: warnings })} className={className} />
  }
  return null
}
