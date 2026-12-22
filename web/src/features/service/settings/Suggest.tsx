import * as RP from '@radix-ui/react-popover'
import { useEffect, useRef, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { SHOWN } from './useSuggest'

export function SuggestPopover({
  open,
  items,
  active,
  onHover,
  onPick,
  label,
  footer,
  children,
}: {
  open: boolean
  items: string[]
  active: number
  onHover: (i: number) => void
  onPick: (s: string) => void
  label: string
  footer?: ReactNode
  children: ReactNode
}) {
  return (
    <RP.Root open={open}>
      <RP.Anchor asChild>{children}</RP.Anchor>
      <RP.Portal>
        <RP.Content
          align="start"
          sideOffset={6}
          collisionPadding={8}
          onOpenAutoFocus={(e) => e.preventDefault()}
          onCloseAutoFocus={(e) => e.preventDefault()}
          onMouseDown={(e) => e.preventDefault()} // keep the focus in the field
          className="z-50 max-h-[min(360px,var(--radix-popover-content-available-height))] w-[var(--radix-popover-trigger-width)] max-w-[calc(100vw-1rem)] overflow-y-auto rounded-card bg-material p-1.5 shadow-float backdrop-blur-xl animate-fade-in"
        >
          <ul role="listbox" aria-label={label}>
            {items.slice(0, SHOWN).map((s, i) => (
              <Option key={s} text={s} active={i === active} onHover={() => onHover(i)} onPick={() => onPick(s)} />
            ))}
          </ul>
          {footer && <p className="px-2.5 pt-1.5 pb-1 text-caption text-fg-subtle">{footer}</p>}
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  )
}

function Option({ text, active, onHover, onPick }: { text: string; active: boolean; onHover: () => void; onPick: () => void }) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (active) ref.current?.scrollIntoView({ block: 'nearest' })
  }, [active])
  return (
    <li
      ref={ref}
      role="option"
      aria-selected={active}
      onMouseMove={onHover}
      onClick={onPick}
      className={cn('flex h-9 cursor-default items-center rounded-control px-2.5', active && 'bg-surface-2')}
    >
      <span className={cn('min-w-0 truncate font-mono text-caption', active ? 'text-fg' : 'text-fg-muted')}>{text}</span>
    </li>
  )
}
