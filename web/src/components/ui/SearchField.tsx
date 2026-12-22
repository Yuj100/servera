import { Search, X } from 'lucide-react'
import { useRef, type InputHTMLAttributes, type ReactNode, type Ref } from 'react'
import { cn } from '@/lib/cn'
import { toField, useSlash } from '@/lib/useSlash'

/**
 * The one field to search in, on a page and in a dialog. It says "Search": what is searched is what stands
 * under it, and its `label` tells whoever hears it. Escape goes one step at a time: what was typed, then
 * the field.
 */
export function SearchField({
  ref,
  label,
  value,
  onChange,
  onClose,
  end,
  className,
  onKeyDown,
  ...rest
}: Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange' | 'className'> & {
  ref?: Ref<HTMLInputElement>
  label: string
  value: string
  onChange: (value: string) => void
  /** A search that comes and goes: its cross is always there, and takes it away. */
  onClose?: () => void
  /** What else stands in the field, in place of its cross. */
  end?: ReactNode
  className?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  useSlash(() => toField(box.current?.querySelector('input')))
  return (
    <div ref={box} className={cn('relative min-w-0', className)}>
      <Search aria-hidden className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-fg-subtle" />
      <input
        ref={ref}
        role="searchbox"
        aria-label={label}
        placeholder="Search"
        spellCheck={false}
        autoComplete="off"
        autoCapitalize="off"
        autoCorrect="off"
        enterKeyHint="search"
        value={value}
        // What it lies in leaves Escape to it.
        data-escape={value || onClose ? '' : undefined}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          onKeyDown?.(e)
          if (e.key !== 'Escape' || e.defaultPrevented) return
          if (value) onChange('')
          else if (onClose) onClose()
          else e.currentTarget.blur()
          e.stopPropagation()
        }}
        className="h-9 w-full rounded-full bg-[var(--field)] pr-9 pl-10 text-body outline-none transition-[background-color,box-shadow] placeholder:text-fg-subtle focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)]"
        {...rest}
      />
      {end ??
        ((value || onClose) && (
          <button
            type="button"
            aria-label={onClose ? 'Close search' : 'Clear'}
            onClick={() => {
              if (onClose) return onClose()
              onChange('')
              box.current?.querySelector('input')?.focus()
            }}
            className="absolute top-1 right-1 flex size-7 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
          >
            <X className="size-4" />
          </button>
        ))}
    </div>
  )
}

/** The same in a menu: its first row, over a hairline. */
export const searchRow = 'h-11 w-full shrink-0 border-b border-border bg-transparent px-4 text-body outline-none placeholder:text-fg-subtle'
