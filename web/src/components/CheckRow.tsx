import type { ReactNode } from 'react'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { cn } from '@/lib/cn'

/** A line of a pane that is taken or left: the whole of it is the checkbox. */
export function CheckRow({
  checked,
  mixed,
  onChange,
  lead,
  title,
  note,
  value,
  tone,
  disabled,
}: {
  checked: boolean
  /** Some of what it stands for is taken. */
  mixed?: boolean
  onChange: () => void
  lead?: ReactNode
  title: ReactNode
  /** What a person has to see to. */
  note?: ReactNode
  value?: ReactNode
  /** A value that says what is wrong wears its colour. */
  tone?: 'warning'
  disabled?: boolean
}) {
  const out = !checked && !mixed
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={mixed ? 'mixed' : checked}
      disabled={disabled}
      onClick={onChange}
      className={cn(
        'flex min-h-[52px] w-full items-center gap-4 px-5 py-2.5 text-left transition-colors first:rounded-t-card last:rounded-b-card focus-visible:-outline-offset-2',
        disabled ? 'cursor-default' : 'hover:bg-surface-2/70',
      )}
    >
      <CheckboxMark checked={checked} mixed={mixed} />
      {lead && <span className={cn('-mr-1 flex shrink-0 transition-opacity duration-surface', out && 'opacity-40')}>{lead}</span>}
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline justify-between gap-4 text-body">
          <span className={cn('min-w-0 truncate transition-colors duration-surface', out ? 'text-fg-muted' : 'font-medium')}>{title}</span>
          {value && <span className={cn('max-w-[60%] shrink-0 truncate', tone === 'warning' ? 'text-warning' : 'text-fg-muted')}>{value}</span>}
        </span>
        {note && <span className={cn('mt-0.5 block text-caption break-words transition-colors duration-surface', out ? 'text-fg-muted' : 'text-warning')}>{note}</span>}
      </span>
    </button>
  )
}
