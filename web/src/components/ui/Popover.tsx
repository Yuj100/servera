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
  /** What it is, for a screen reader: a panel shows no title. */
  label?: string
  /** Focus the panel itself on opening, not its first button: for panels that are read before they are used. */
  focusPanel?: boolean
  align?: 'start' | 'center' | 'end'
  side?: 'top' | 'bottom' | 'left' | 'right'
  className?: string
  onKeyDown?: (e: KeyboardEvent<HTMLElement>) => void
}) {
  return (
    <RP.Portal>
      <RP.Content
        aria-label={label}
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
        className={cn(
          // Never wider than the screen, so a popover on a phone stays whole (ADR 0049).
          'z-50 w-72 max-w-[calc(100vw-1rem)] over overflow-hidden rounded-card bg-surface shadow-float focus:outline-none',
          'origin-(--radix-popover-content-transform-origin) data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
          className,
        )}
      >
        {children}
      </RP.Content>
    </RP.Portal>
  )
}
