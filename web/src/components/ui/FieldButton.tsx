import { ChevronDown } from 'lucide-react'
import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

/** A field that is chosen and not typed: it looks like an Input, and opens a menu or a list. */
export const FieldButton = forwardRef<
  HTMLButtonElement,
  ButtonHTMLAttributes<HTMLButtonElement> & {
    icon?: ReactNode
    /** Nothing is chosen: the words say what would be. */
    empty?: boolean
    /** Something else is at its end. */
    noChevron?: boolean
  }
>(function FieldButton({ icon, empty, noChevron, className, children, ...rest }, ref) {
  return (
    <button
      ref={ref}
      type="button"
      className={cn(
        'flex h-10 w-full items-center gap-2.5 rounded-control bg-[var(--field)] pr-3 pl-3.5 text-left text-body transition-[box-shadow] disabled:cursor-default data-[state=open]:shadow-[inset_0_0_0_1.5px_var(--fg)]',
        className,
      )}
      {...rest}
    >
      {icon && <span className="flex shrink-0 [&>svg]:size-4">{icon}</span>}
      <span className={cn('min-w-0 flex-1 truncate', empty && 'text-fg-subtle')}>{children}</span>
      {!noChevron && <ChevronDown className="size-4 shrink-0 text-fg-subtle" aria-hidden />}
    </button>
  )
})
