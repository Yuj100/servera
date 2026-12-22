import type { ReactNode } from 'react'
import { chooseByArrow } from '@/lib/arrows'
import { cn } from '@/lib/cn'

/** A question that one of a few Choices answers, and one of them always is the answer. */
export function Choices({ label, className, children }: { label: string; className: string; children: ReactNode }) {
  return (
    <div role="radiogroup" aria-label={label} onKeyDown={chooseByArrow} className={className}>
      {children}
    </div>
  )
}

/** One option of Choices that needs a line to tell it from the next; the chosen one is outlined. */
export function Choice({
  on,
  onSelect,
  title,
  text,
  badge,
  disabled,
}: {
  on: boolean
  onSelect: () => void
  title: string
  text?: string
  badge?: string
  disabled?: boolean
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      // Tab stops at the one that is chosen; the arrows go through the others.
      tabIndex={on ? 0 : -1}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        'flex flex-col items-start gap-1 rounded-card bg-surface-2 px-4 py-3.5 text-left transition-shadow disabled:opacity-50',
        on ? 'shadow-[inset_0_0_0_1.5px_var(--fg)]' : 'hover:shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
      )}
    >
      <span className="flex w-full items-baseline justify-between gap-2.5">
        <span className="text-body font-semibold">{title}</span>
        {badge && <span className="text-caption text-fg-muted">{badge}</span>}
      </span>
      {text && <span className="text-caption leading-snug text-fg-muted">{text}</span>}
    </button>
  )
}
