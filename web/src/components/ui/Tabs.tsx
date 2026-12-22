import type { ReactNode } from 'react'
import { chooseByArrow, tabStop } from '@/lib/arrows'
import { cn } from '@/lib/cn'
import { useMarker } from './useMarker'

export const segmentRow = 'relative isolate inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-full bg-surface-2 p-0.5 [scrollbar-width:none]'
export const segment =
  'inline-flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-full px-3.5 text-caption font-medium whitespace-nowrap text-fg-muted transition-colors hover:text-fg [&>svg]:size-4'

/** The raised piece under the chosen segment; it travels to the next one. */
export function Thumb() {
  return <span data-marker aria-hidden className="absolute top-0.5 bottom-0.5 left-0 -z-10 rounded-full bg-[var(--segment)] shadow-raised duration-surface" />
}

/** A segmented control: a range, a filter, one of a few views of the same thing (experience.md, "Sizes"). */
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
  const values = options.map((o) => o.value)
  return (
    <div ref={row} role="radiogroup" aria-label={label} onKeyDown={chooseByArrow} className={cn(segmentRow, className)}>
      <Thumb />
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          tabIndex={tabStop(values, value, o.value)}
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
