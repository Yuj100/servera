import * as RT from '@radix-ui/react-tabs'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { useMarker } from './useMarker'

export const TabsRoot = RT.Root
export const TabsContent = RT.Content

const segmentRow = 'relative isolate inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-full bg-surface-2 p-0.5 [scrollbar-width:none]'
const segment =
  'inline-flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-full px-3.5 text-caption font-medium whitespace-nowrap text-fg-muted transition-colors hover:text-fg [&>svg]:size-4'

/** The raised piece under the chosen segment; it travels to the next one. */
function Thumb() {
  return <span data-marker aria-hidden className="absolute top-0.5 bottom-0.5 left-0 -z-10 rounded-full bg-[var(--segment)] shadow-raised duration-surface" />
}

/** A segmented control as tabs: switches between views of the same thing (experience.md, "Sizes"). */
export function TabsList({ children, className, label }: { children: ReactNode; className?: string; label: string }) {
  const row = useMarker<HTMLDivElement>()
  return (
    <div className={cn('pb-3', className)}>
      <RT.List ref={row} aria-label={label} className={segmentRow}>
        <Thumb />
        {children}
      </RT.List>
    </div>
  )
}

export function TabsTrigger({ value, children }: { value: string; children: ReactNode }) {
  return (
    <RT.Trigger value={value} className={cn(segment, 'data-[state=active]:text-fg')}>
      {children}
    </RT.Trigger>
  )
}

/** The same control where it chooses a value: a range, a filter, grid or list. */
export function Segmented<T extends string>({
  label,
  value,
  onChange,
  options,
  className,
}: {
  label: string
  value: T
  onChange: (v: T) => void
  options: ReadonlyArray<{ value: T; label: ReactNode; /** Read out, and shown on hover, when the label is an icon. */ name?: string }>
  className?: string
}) {
  const row = useMarker<HTMLDivElement>()
  return (
    <div ref={row} role="radiogroup" aria-label={label} className={cn(segmentRow, className)}>
      <Thumb />
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          aria-label={o.name}
          title={o.name}
          onClick={() => onChange(o.value)}
          className={cn(segment, o.name && 'px-2.5', o.value === value && 'text-fg')}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

/** Underlined tabs: the parts of one thing, or the places of a page. The line travels to the next. */
export function UnderlineTabs({ children, label, className }: { children: ReactNode; label: string; className?: string }) {
  const row = useMarker<HTMLElement>()
  return (
    <nav ref={row} aria-label={label} className={cn('relative flex items-stretch gap-5 overflow-x-auto [scrollbar-width:none] sm:gap-6', className)}>
      {children}
      <span data-marker aria-hidden className="absolute bottom-0 left-0 h-0.5 rounded-full bg-fg duration-surface" />
    </nav>
  )
}

/** What a link or a button in UnderlineTabs looks like; it says it is current with aria-current="page". */
export const underlineTab =
  'flex h-11 shrink-0 items-center gap-1.5 text-lead font-medium whitespace-nowrap text-fg-muted transition-colors hover:text-fg aria-[current=page]:text-fg'
