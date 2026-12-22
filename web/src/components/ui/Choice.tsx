import { cn } from '@/lib/cn'

/** One option of a radio group that needs a line to tell it from the next; the chosen one is outlined. */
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
