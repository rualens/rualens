import { Popover as PopoverPrimitive, Tooltip as TooltipPrimitive } from 'radix-ui'
import { useSyncExternalStore, type ReactNode } from 'react'

const coarse = typeof matchMedia === 'function' ? matchMedia('(pointer: coarse)') : null
const subscribe = (cb: () => void) => {
  coarse?.addEventListener('change', cb)
  return () => coarse?.removeEventListener('change', cb)
}

const content = 'z-50 max-w-72 rounded-md border border-line bg-surface px-2.5 py-1.5 text-xs text-ink shadow-pop'

/** Tip shows a hint on hover and focus, and on tap where there is no hover. */
export function Tip({ content: text, children }: { content: ReactNode; children: ReactNode }) {
  const isCoarse = useSyncExternalStore(subscribe, () => coarse?.matches ?? false, () => false)
  if (isCoarse) {
    return (
      <PopoverPrimitive.Root>
        <PopoverPrimitive.Trigger asChild>{children}</PopoverPrimitive.Trigger>
        <PopoverPrimitive.Portal>
          <PopoverPrimitive.Content sideOffset={6} collisionPadding={8} className={content}>
            {text}
          </PopoverPrimitive.Content>
        </PopoverPrimitive.Portal>
      </PopoverPrimitive.Root>
    )
  }
  return (
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root>
        <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
        <TooltipPrimitive.Portal>
          <TooltipPrimitive.Content sideOffset={6} collisionPadding={8} className={content}>
            {text}
          </TooltipPrimitive.Content>
        </TooltipPrimitive.Portal>
      </TooltipPrimitive.Root>
    </TooltipPrimitive.Provider>
  )
}
