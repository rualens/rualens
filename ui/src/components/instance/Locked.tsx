import { Lock } from 'lucide-react'
import { useTranslation } from 'react-i18next'

/** Locked tells that a group of instance settings comes from the environment, naming the variables that lock it. */
export function Locked({ names }: { names: string[] }) {
  const { t } = useTranslation()
  return (
    <p className="flex items-start gap-2 rounded-md bg-surface-2 p-3 text-sm text-ink-2">
      <Lock className="mt-0.5 size-4 shrink-0" aria-hidden />
      <span>{t('instance.lockedHelp', { names: names.join(', ') })}</span>
    </p>
  )
}
