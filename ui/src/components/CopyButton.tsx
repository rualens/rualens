import { Check, Copy } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from './ui'

/** CopyButton copies text to the clipboard and confirms it for a moment. */
export function CopyButton({ text, label }: { text: string; label?: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const timer = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(timer)
  }, [copied])
  return (
    <Button
      size="sm"
      variant="ghost"
      onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
      aria-live="polite"
    >
      {copied ? <Check className="size-4 text-good" aria-hidden /> : <Copy className="size-4" aria-hidden />}
      {copied ? t('copy.copied') : (label ?? t('copy.copy'))}
    </Button>
  )
}

/** SuggestedRecord shows a DNS record to publish with a copy button, and the actions given. */
export function SuggestedRecord({ name, value, type = 'TXT', actions }: { name?: string; value: string; type?: string; actions?: ReactNode }) {
  const { t } = useTranslation()
  return (
    <div className="rounded-md border border-line bg-surface-2">
      <div className="flex items-center justify-between gap-2 border-b border-line py-1 pr-1 pl-2">
        <span className="min-w-0 truncate text-xs text-ink-3">
          {t('copy.suggestedRecord')}
          {name && ` · ${type} ${name}`}
        </span>
        <span className="flex shrink-0 items-center">
          {actions}
          <CopyButton text={value} />
        </span>
      </div>
      <pre className="overflow-x-auto p-2 font-mono text-xs break-all whitespace-pre-wrap">{value}</pre>
    </div>
  )
}
