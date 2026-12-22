import * as DM from '@radix-ui/react-dropdown-menu'
import { Check } from 'lucide-react'
import { useCallback, useRef, type ComponentProps, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import { DOUBLE_CLICK } from '@/lib/motion'
import { swallowSecond } from '@/lib/secondClick'

export const MenuRoot = DM.Root

/** Opens the menu, or closes it. A double click is one press. */
export function MenuTrigger({ onPointerDown, ...props }: ComponentProps<typeof DM.Trigger>) {
  const pressed = useRef(-DOUBLE_CLICK)
  return (
    <DM.Trigger
      {...props}
      onPointerDown={(e) => {
        onPointerDown?.(e)
        if (e.timeStamp - pressed.current < DOUBLE_CLICK) e.preventDefault()
        else pressed.current = e.timeStamp
      }}
    />
  )
}

/** The surface and a row of a menu, also for a list that is more than one: with a field to search in. */
export const menuSurface = 'z-50 max-w-[calc(100vw-1rem)] rounded-menu bg-material p-1.5 shadow-float backdrop-blur-xl backdrop-saturate-150'
const rowShape = 'flex cursor-default items-center gap-2.5 rounded-control px-2.5 text-body outline-none select-none'
/** Under a finger a row is as high as a finger. */
const rowHeight = 'h-9 pointer-coarse:h-11'
export const menuRow = `${rowShape} ${rowHeight}`

/** The button that opened a menu. */
const buttonOf = (menu: Element | null | undefined) => document.getElementById(menu?.getAttribute('aria-labelledby') ?? '')

export function MenuContent({
  children,
  align = 'end',
  alignOffset,
  side = 'bottom',
  className,
  labelledBy,
  onCloseAutoFocus,
}: {
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  alignOffset?: number
  side?: 'top' | 'bottom' | 'left' | 'right'
  className?: string
  /** The id of its button, where that has one of its own for a label: the menu is named after it. */
  labelledBy?: string
  /** Call preventDefault() to keep focus where it is, e.g. when an item opened a dialog. */
  onCloseAutoFocus?: (e: Event) => void
}) {
  const opened = useRef(-DOUBLE_CLICK)
  const came = useCallback((el: Element | null) => {
    if (el) opened.current = performance.now()
  }, [])
  return (
    <DM.Portal>
      <DM.Content
        ref={came}
        // Where the button is out of reach, the second half of its double click lands beside the menu.
        onPointerDownOutside={(e) => e.detail.originalEvent.timeStamp - opened.current < DOUBLE_CLICK && e.preventDefault()}
        align={align}
        alignOffset={alignOffset}
        side={side}
        sideOffset={6}
        collisionPadding={8}
        {...(labelledBy && { 'aria-labelledby': labelledBy })}
        onCloseAutoFocus={(e) => {
          onCloseAutoFocus?.(e)
          const button = buttonOf(e.currentTarget as HTMLElement)
          if (e.defaultPrevented || !button) return
          e.preventDefault()
          // A dialog that an item opened has the focus already.
          if (!document.activeElement?.closest('[role="dialog"]')) giveFocusBack(button)
        }}
        className={cn(
          'min-w-48 max-h-(--radix-dropdown-menu-content-available-height) overflow-x-hidden overflow-y-auto overscroll-contain',
          menuSurface,
          'origin-(--radix-dropdown-menu-content-transform-origin) data-[state=closed]:pointer-events-none data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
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
  const item = (
    <DM.Item
      data-danger={danger || undefined}
      disabled={disabled}
      onSelect={(e) => {
        const button = buttonOf((e.currentTarget as HTMLElement).closest('[role="menu"]'))
        swallowSecond()
        // Once the menu has let the focus go: a dialog gives it back to what had it when it opened,
        // which is to be the menu's button and not an item that is gone by then.
        setTimeout(() => {
          if (button) giveFocusBack(button)
          onSelect?.()
        })
      }}
      className={cn(
        rowShape,
        hint ? 'min-h-9 py-2 [&_.menu-icon]:self-start [&_.menu-icon]:pt-px' : rowHeight,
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
  if (!danger) return item
  // What takes something away stands below a line in every menu: it draws its own, unless there is one or nothing is above it.
  return (
    <>
      <DM.Separator className="mx-2 my-1 hidden h-px bg-border [:not([role=separator],[data-danger])+&]:block" />
      {item}
    </>
  )
}

/** A menu that sets a value: one MenuChoice for each it can have, a check at the one it has. */
export function MenuChoices<T extends string>({ value, onChange, children }: { value: T; onChange: (v: T) => void; children: ReactNode }) {
  return (
    <DM.RadioGroup value={value} onValueChange={(v) => onChange(v as T)}>
      {children}
    </DM.RadioGroup>
  )
}

export function MenuChoice({ value, icon, hint, disabled, children }: { value: string; icon?: ReactNode; hint?: string; disabled?: boolean; children: ReactNode }) {
  return (
    <DM.RadioItem
      value={value}
      disabled={disabled}
      onSelect={swallowSecond}
      className={cn(
        rowShape,
        'text-fg data-[disabled]:opacity-50 data-[highlighted]:bg-surface-3',
        hint ? 'min-h-9 py-2' : rowHeight,
      )}
    >
      {icon && <span className="flex w-4 shrink-0 items-center justify-center text-fg-muted [&>svg]:size-4">{icon}</span>}
      <span className="min-w-0 flex-1">
        <span className="block truncate">{children}</span>
        {hint && <span className="mt-0.5 block text-caption leading-snug text-fg-muted">{hint}</span>}
      </span>
      <DM.ItemIndicator className="shrink-0">
        <Check className="size-4" aria-hidden />
      </DM.ItemIndicator>
    </DM.RadioItem>
  )
}

/** Something that is on or off. The menu stays open, so several can be set at once. */
export function MenuCheckItem({ icon, children, checked, onChange }: { icon?: ReactNode; children: ReactNode; checked: boolean; onChange: (on: boolean) => void }) {
  return (
    <DM.CheckboxItem
      checked={checked}
      onCheckedChange={onChange}
      onSelect={(e) => e.preventDefault()}
      className={cn(menuRow, 'text-fg data-[highlighted]:bg-surface-3')}
    >
      {icon && <span className="flex w-4 shrink-0 items-center justify-center text-fg-muted [&>svg]:size-4">{icon}</span>}
      <span className="min-w-0 flex-1 truncate">{children}</span>
      <DM.ItemIndicator className="shrink-0">
        <Check className="size-4" aria-hidden />
      </DM.ItemIndicator>
    </DM.CheckboxItem>
  )
}

export function MenuSeparator() {
  return <DM.Separator className="mx-2 my-1 h-px bg-border" />
}
