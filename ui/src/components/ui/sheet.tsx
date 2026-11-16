import { XIcon } from 'lucide-react'
import { Dialog as SheetPrimitive } from 'radix-ui'
import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '../../lib/utils'

export const Sheet = SheetPrimitive.Root
export const SheetTrigger = SheetPrimitive.Trigger
export const SheetClose = SheetPrimitive.Close
export const SheetTitle = SheetPrimitive.Title

/** SheetContent slides in from the right, or up from the bottom with side="bottom". */
export function SheetContent({
  className,
  children,
  side = 'right',
  ...props
}: ComponentProps<typeof SheetPrimitive.Content> & { side?: 'right' | 'left' | 'bottom' }) {
  return (
    <SheetPrimitive.Portal>
      <SheetPrimitive.Overlay className="sheet-overlay fixed inset-0 z-50 bg-(--scrim)" />
      <SheetPrimitive.Content
        data-side={side}
        className={cn(
          'sheet fixed z-50 flex flex-col bg-surface text-ink shadow-pop outline-none',
          side === 'right' && 'inset-y-0 right-0 w-full sm:inset-y-2 sm:right-2 sm:w-[min(520px,calc(100%-1rem))] sm:rounded-lg',
          side === 'left' && 'inset-y-0 left-0 w-[min(300px,calc(100%-3rem))]',
          side === 'bottom' && 'inset-x-0 bottom-0 max-h-[90dvh] rounded-t-lg',
          className,
        )}
        {...props}
      >
        {children}
      </SheetPrimitive.Content>
    </SheetPrimitive.Portal>
  )
}

export function SheetHeader({
  title,
  description,
  icon,
  children,
}: {
  title: string
  description?: string
  /** Shown before the title, such as an avatar. */
  icon?: React.ReactNode
  children?: React.ReactNode
}) {
  const { t } = useTranslation()
  return (
    <div className="flex items-start justify-between gap-3 border-b border-line px-5 py-4">
      {icon}
      <div className="min-w-0 flex-1">
        <SheetPrimitive.Title className="text-base font-medium break-words">{title}</SheetPrimitive.Title>
        {description ? (
          <SheetPrimitive.Description className="mt-0.5 text-sm text-ink-3">{description}</SheetPrimitive.Description>
        ) : (
          <SheetPrimitive.Description className="sr-only">{title}</SheetPrimitive.Description>
        )}
        {children}
      </div>
      <SheetPrimitive.Close className="grid size-8 shrink-0 place-items-center rounded-md text-ink-3 hover:bg-surface-2 hover:text-ink focus-visible:outline-2 focus-visible:outline-accent pointer-coarse:size-11" aria-label={t('common.close')}>
        <XIcon className="size-4" />
      </SheetPrimitive.Close>
    </div>
  )
}

export function SheetBody({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('min-h-0 flex-1 overflow-y-auto px-5 py-4', className)} {...props} />
}

export function SheetFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3', className)} {...props} />
}
