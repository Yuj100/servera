import * as RP from '@radix-ui/react-popover'
import { useEffect, useRef, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { SHOWN, type useSuggest } from './useSuggest'

/** The list of a field with suggestions (useSuggest), as wide as the field. It wraps the field. */
export function SuggestPopover({
  suggest,
  items,
  label,
  mono,
  footer,
  children,
}: {
  suggest: ReturnType<typeof useSuggest>
  items: string[]
  label: string
  /** Paths and commands, not words. */
  mono?: boolean
  footer?: ReactNode
  children: ReactNode
}) {
  return (
    <RP.Root open={suggest.open}>
      <RP.Anchor asChild>{children}</RP.Anchor>
      <RP.Portal>
        <RP.Content
          align="start"
          sideOffset={6}
          collisionPadding={8}
          onOpenAutoFocus={(e) => e.preventDefault()}
          onCloseAutoFocus={(e) => e.preventDefault()}
          onMouseDown={(e) => e.preventDefault()} // the field keeps the focus
          className={cn(
            'z-50 flex max-h-[min(20rem,var(--radix-popover-content-available-height))] w-(--radix-popover-trigger-width) max-w-[calc(100vw-1rem)] flex-col rounded-menu bg-material shadow-float backdrop-blur-xl backdrop-saturate-150',
            'origin-(--radix-popover-content-transform-origin) data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
          )}
        >
          <ul id={suggest.list} role="listbox" aria-label={label} className="min-h-0 overflow-y-auto p-1.5">
            {items.slice(0, SHOWN).map((s, i) => (
              <Option key={s} id={`${suggest.list}-${i}`} text={s} mono={mono} active={i === suggest.active} onHover={() => suggest.setActive(i)} onPick={() => suggest.pick(s)} />
            ))}
          </ul>
          {footer && <p className="px-4 pb-3 text-caption text-fg-muted">{footer}</p>}
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  )
}

function Option({ id, text, mono, active, onHover, onPick }: { id: string; text: string; mono?: boolean; active: boolean; onHover: () => void; onPick: () => void }) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (active) ref.current?.scrollIntoView({ block: 'nearest' })
  }, [active])
  return (
    <li
      ref={ref}
      id={id}
      role="option"
      aria-selected={active}
      onMouseMove={onHover}
      onClick={onPick}
      className={cn('flex h-9 cursor-default items-center rounded-control px-2.5', mono ? 'font-mono text-caption' : 'text-body', active && 'bg-surface-3')}
    >
      <span className="min-w-0 truncate">{text}</span>
    </li>
  )
}
