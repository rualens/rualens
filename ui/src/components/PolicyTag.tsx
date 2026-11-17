import { useTranslation } from 'react-i18next'
import { Badge } from './ui'

/** PolicyTag shows a domain's published DMARC policy as p=…, that its parent's applies, or that it has none. */
export function PolicyTag({ policy, parent }: { policy: string | null; parent?: string }) {
  const { t } = useTranslation()
  if (policy === null) return <span className="text-ink-3">–</span>
  if (!policy && parent) {
    return (
      <span className="text-xs whitespace-nowrap text-ink-3" title={t('health.dmarc.inherited', { parent })}>
        {t('policyTag.from', { parent })}
      </span>
    )
  }
  if (!policy) return <Badge tone="critical">{t('policyTag.none')}</Badge>
  return <span className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs whitespace-nowrap text-ink-2">p={policy}</span>
}
