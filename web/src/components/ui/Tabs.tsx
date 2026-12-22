import type { ReactNode } from 'react'
import { chooseByArrow, tabStop } from '@/lib/arrows'
import { cn } from '@/lib/cn'
import { useMarker } from './useMarker'

export const segmentRow = 'relative isolate inline-flex max-w-full items-center gap-0.5 rounded-full bg-surface-2 p-0.5'
export const segment =
  // Where there is little room it shares what there is, and gives up air before words.
  'inline-flex h-8 min-w-0 pointer-coarse:h-10 flex-auto items-center justify-center gap-1.5 truncate rounded-full px-3.5 text-caption max-sm:px-2.5 font-medium whitespace-nowrap text-fg-muted transition-colors hover:text-fg aria-checked:text-fg [&>svg]:size-4'

/** The raised piece under the chosen segment; it travels to the next one. */
export function Thumb() {
  return <span data-marker aria-hidden className="absolute top-0.5 bottom-0.5 left-0 -z-10 rounded-full bg-[var(--segment)] shadow-raised duration-surface ease-out-soft" />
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
          className={cn(segment, o.name && 'px-2.5')}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
