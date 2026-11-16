import { Toaster as Sonner } from 'sonner'

import { useThemePref } from '../../lib/theme'

/** Toaster renders the toasts raised with `toast()` from sonner, in the current theme. */
export function Toaster() {
  const theme = useThemePref()
  return (
    <Sonner
      theme={theme}
      position="bottom-center"
      toastOptions={{ className: '!rounded-lg !border-line !bg-surface !text-ink !shadow-pop !font-sans' }}
    />
  )
}
