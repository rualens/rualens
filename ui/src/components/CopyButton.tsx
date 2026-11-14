import { Check, Copy } from 'lucide-react'
import { useEffect, useState } from 'react'

import { Button } from './ui'

/** CopyButton copies text to the clipboard and confirms it for a moment. */
export function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const t = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(t)
  }, [copied])
  return (
    <Button
      size="sm"
      variant="ghost"
      onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}
      aria-live="polite"
    >
      {copied ? <Check className="size-4 text-good" aria-hidden /> : <Copy className="size-4" aria-hidden />}
      {copied ? 'Copied' : label}
    </Button>
  )
}

/** SuggestedRecord shows a DNS record to publish with a copy button. */
export function SuggestedRecord({ name, value, type = 'TXT' }: { name?: string; value: string; type?: string }) {
  return (
    <div className="rounded-md border border-line bg-surface-2">
      <div className="flex items-center justify-between gap-2 border-b border-line py-1 pr-1 pl-2">
        <span className="min-w-0 truncate text-xs text-ink-3">
          Suggested record{name && ` · ${type} ${name}`}
        </span>
        <CopyButton text={value} />
      </div>
      <pre className="overflow-x-auto p-2 font-mono text-xs break-all whitespace-pre-wrap">{value}</pre>
    </div>
  )
}
