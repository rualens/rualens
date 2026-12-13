import { ArrowUpCircle, Shield, ShieldAlert, ShieldX } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { levelClass, levelLabel, type UpdateLevel } from '../lib/updates'
import { cn } from '../lib/utils'

const levelIcon = {
  critical: ShieldX,
  high: ShieldAlert,
  medium: ShieldAlert,
  low: Shield,
  unspecified: ShieldAlert,
  none: ArrowUpCircle,
}

/** UpdateIcon is the icon of an update level. */
export function UpdateIcon({ level, className }: { level: UpdateLevel; className?: string }) {
  const Icon = levelIcon[level]
  return <Icon className={className} aria-hidden />
}

/** SeverityChip shows how urgent an update is: the severity of its security fixes, or Update without any. */
export function SeverityChip({ level, className }: { level: UpdateLevel; className?: string }) {
  const { t } = useTranslation()
  return (
    <span
      className={cn(
        'inline-flex h-5.5 items-center gap-1 rounded-full px-2 text-xs font-medium whitespace-nowrap',
        levelClass[level],
        className,
      )}
    >
      <UpdateIcon level={level} className="size-3.5" />
      {t(levelLabel[level])}
    </span>
  )
}
