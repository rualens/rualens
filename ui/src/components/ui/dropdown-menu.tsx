import { CheckIcon } from 'lucide-react'
import { DropdownMenu as MenuPrimitive } from 'radix-ui'
import type { ComponentProps } from 'react'

import { cn } from '../../lib/utils'

export const DropdownMenu = MenuPrimitive.Root
export const DropdownMenuTrigger = MenuPrimitive.Trigger

export function DropdownMenuContent({ className, align = 'start', sideOffset = 6, ...props }: ComponentProps<typeof MenuPrimitive.Content>) {
  return (
    <MenuPrimitive.Portal>
      <MenuPrimitive.Content
        align={align}
        sideOffset={sideOffset}
        collisionPadding={8}
        className={cn('z-50 min-w-56 max-w-[calc(100vw-1rem)] rounded-lg border border-line bg-surface p-1.5 text-ink shadow-pop outline-none', className)}
        {...props}
      />
    </MenuPrimitive.Portal>
  )
}

export function DropdownMenuItem({
  className,
  tone,
  selected,
  children,
  ...props
}: ComponentProps<typeof MenuPrimitive.Item> & { tone?: 'danger'; selected?: boolean }) {
  return (
    <MenuPrimitive.Item
      className={cn(
        'flex h-8.5 cursor-pointer items-center gap-2.5 rounded-md px-2.5 text-sm text-ink outline-none select-none pointer-coarse:h-11',
        'data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[highlighted]:bg-surface-2',
        "[&_svg:not([class*='size-'])]:size-4 [&_svg]:shrink-0 [&_svg]:text-ink-2",
        tone === 'danger' && 'text-critical-ink [&_svg]:text-critical-ink',
        className,
      )}
      {...props}
    >
      {children}
      {selected && <CheckIcon className="ml-auto" aria-hidden />}
    </MenuPrimitive.Item>
  )
}

export function DropdownMenuLabel({ className, ...props }: ComponentProps<typeof MenuPrimitive.Label>) {
  return <MenuPrimitive.Label className={cn('px-2.5 pt-2 pb-1 text-xs font-medium text-ink-3', className)} {...props} />
}

export function DropdownMenuSeparator({ className, ...props }: ComponentProps<typeof MenuPrimitive.Separator>) {
  return <MenuPrimitive.Separator className={cn('-mx-1.5 my-1.5 h-px bg-line', className)} {...props} />
}
