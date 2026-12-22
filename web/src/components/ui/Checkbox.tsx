import { Check, Minus } from 'lucide-react'
import { cn } from '@/lib/cn'

/** The visual box only; the row around it is the control (role="checkbox"). */
export function CheckboxMark({ checked, mixed }: { checked: boolean; mixed?: boolean }) {
  const on = checked || mixed
  return (
    <span
      aria-hidden
      className={cn(
        'flex size-[18px] shrink-0 items-center justify-center rounded-tick transition-colors',
        on ? 'bg-accent text-accent-fg' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
      )}
    >
      {mixed && !checked ? <Minus className="size-3" strokeWidth={3} /> : checked && <Check className="size-3" strokeWidth={3} />}
    </span>
  )
}

/** The same where one of several is chosen (role="radio"). */
export function RadioMark({ checked }: { checked: boolean }) {
  return (
    <span
      aria-hidden
      className={cn(
        'flex size-[18px] shrink-0 items-center justify-center rounded-full transition-colors',
        checked ? 'bg-accent' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
      )}
    >
      {checked && <span className="size-1.5 rounded-full bg-accent-fg animate-fade-in" />}
    </span>
  )
}
