import * as RP from '@radix-ui/react-popover'
import type { ComponentProps, KeyboardEvent, ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const PopoverRoot = RP.Root
export const PopoverAnchor = RP.Anchor

/** Opens it, or closes it. A double click is one press. */
export function PopoverTrigger({ onClick, ...props }: ComponentProps<typeof RP.Trigger>) {
  return (
    <RP.Trigger
      {...props}
      onClick={(e) => {
        onClick?.(e)
        if (e.detail > 1) e.preventDefault()
      }}
    />
  )
}

/** A floating panel with something in it: pickers with search, the one list, small feeds. */
export function PopoverContent({
  children,
  align = 'start',
  side = 'bottom',
  className,
  focusPanel = false,
  label,
  onKeyDown,
}: {
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  side?: 'top' | 'bottom' | 'left' | 'right'
  className?: string
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void
} & (
  | { focusPanel?: false; label?: string }
  /** The panel itself has the focus on opening, not its first button: it is read before it is used, and says what it is. */
  | { focusPanel: true; label: string }
)) {
  return (
    <RP.Portal>
      <RP.Content
        onKeyDown={onKeyDown}
        align={align}
        side={side}
        sideOffset={8}
        collisionPadding={8}
        onOpenAutoFocus={(e) => {
          if (!focusPanel) return
          e.preventDefault()
          ;(e.target as HTMLElement).focus()
        }}
        aria-label={label}
        className={cn(
          // Never larger than the room there is, so a popover on a phone stays whole (ADR 0049).
          'z-50 w-72 max-w-[calc(100vw-1rem)] max-h-(--radix-popover-content-available-height) over overflow-x-hidden overflow-y-auto overscroll-contain rounded-card bg-surface shadow-float focus:outline-none',
          'origin-(--radix-popover-content-transform-origin) data-[state=closed]:pointer-events-none data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
          className,
        )}
      >
        {children}
      </RP.Content>
    </RP.Portal>
  )
}
