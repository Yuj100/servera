import * as DM from '@radix-ui/react-dropdown-menu'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export const MenuRoot = DM.Root
export const MenuTrigger = DM.Trigger

export function MenuContent({
  children,
  align = 'end',
  alignOffset,
  side = 'bottom',
  className,
  onCloseAutoFocus,
}: {
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  alignOffset?: number
  side?: 'top' | 'bottom' | 'left' | 'right'
  className?: string
  /** Call preventDefault() to keep focus where it is, e.g. when an item opened a dialog. */
  onCloseAutoFocus?: (e: Event) => void
}) {
  return (
    <DM.Portal>
      <DM.Content
        align={align}
        alignOffset={alignOffset}
        side={side}
        sideOffset={6}
        collisionPadding={8}
        onCloseAutoFocus={onCloseAutoFocus}
        className={cn(
          'min-w-48',
          menuSurface,
          'origin-(--radix-dropdown-menu-content-transform-origin) data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
          className,
        )}
      >
        {children}
      </DM.Content>
    </DM.Portal>
  )
}

export function MenuItem({
  children,
  onSelect,
  icon,
  danger,
  disabled,
  hint,
}: {
  children: ReactNode
  onSelect?: () => void
  icon?: ReactNode
  danger?: boolean
  disabled?: boolean
  /** A second line saying what the item does, when its name alone would not. */
  hint?: string
}) {
  return (
    <DM.Item
      disabled={disabled}
      onSelect={onSelect}
      className={cn(
        'flex cursor-default items-center gap-2.5 rounded-control px-2.5 text-body outline-none select-none',
        hint ? 'min-h-9 py-2 [&_.menu-icon]:self-start [&_.menu-icon]:pt-px' : 'h-9',
        'data-[disabled]:opacity-50 data-[highlighted]:bg-surface-3',
        danger ? 'text-danger [&_.menu-icon]:text-danger data-[highlighted]:bg-danger-soft' : 'text-fg',
      )}
    >
      {icon && <span className="menu-icon shrink-0 text-fg-muted [&>svg]:size-4">{icon}</span>}
      {hint ? (
        <span className="flex min-w-0 flex-col">
          <span>{children}</span>
          <span className="menu-icon text-micro leading-snug text-fg-subtle">{hint}</span>
        </span>
      ) : (
        children
      )}
    </DM.Item>
  )
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DM.Label className="px-2 pt-1.5 pb-1 text-micro font-semibold text-fg-subtle">{children}</DM.Label>
}

export function MenuSeparator() {
  return <DM.Separator className="mx-2 my-1 h-px bg-border" />
}

/** The surface and a row of a menu, also for a list that is more than one: with a field to find in. */
export const menuSurface = 'z-50 max-w-[calc(100vw-1rem)] rounded-menu bg-material p-1.5 shadow-float backdrop-blur-xl backdrop-saturate-150'
export const menuRow = 'flex h-9 cursor-default items-center gap-2.5 rounded-control px-2.5 text-body outline-none select-none'
