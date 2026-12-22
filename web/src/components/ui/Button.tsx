import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Spinner } from './Spinner'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'destructive'
type Size = 'xs' | 'sm' | 'md' | 'lg'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  loading?: boolean
  icon?: ReactNode
}

// One filled (accent) button per view at most; the rest are raised or plain (experience.md).
const variants: Record<Variant, string> = {
  primary: 'bg-accent text-accent-fg hover:bg-accent-hover active:scale-[0.98]',
  secondary: 'bg-surface-2 text-fg hover:bg-surface-3 active:scale-[0.98]',
  ghost: 'text-fg-muted hover:text-fg hover:bg-surface-2',
  danger: 'bg-danger-strong text-white hover:brightness-110 active:scale-[0.98]',
  // Lists and settings: red words; the filled red is kept for the last question.
  destructive: 'bg-surface-2 text-danger hover:bg-danger-soft active:scale-[0.98]',
}

const sizes: Record<Size, string> = {
  xs: 'h-7 px-2.5 text-caption gap-1',
  sm: 'h-8 px-3.5 text-caption gap-1.5',
  md: 'h-9 px-4 text-body gap-2',
  /** The one thing to do on a page that has nothing else yet. */
  lg: 'h-11 px-5 text-lead gap-2',
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'secondary', size = 'md', loading, icon, className, children, disabled, type = 'button', onClick, ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      onClick={(e) => {
        // The second half of a double click can come before the page knows that the first one sent the
        // form: a token would be made twice.
        if (type === 'submit' && e.detail > 1) e.preventDefault()
        else onClick?.(e)
      }}
      className={cn(
        'inline-flex shrink-0 select-none items-center justify-center rounded-full font-medium whitespace-nowrap transition-[background-color,color,scale] duration-press',
        // A main button that cannot be pressed goes quiet: black at half strength would be the heaviest
        // thing on the page. While it works it keeps its colour.
        'disabled:pointer-events-none',
        !loading && (variant === 'primary' || variant === 'danger' ? 'disabled:bg-surface-3 disabled:text-fg-subtle' : 'disabled:opacity-50'),
        variants[variant],
        sizes[size],
        className,
      )}
      {...rest}
    >
      {loading ? <Spinner className="size-3.5" /> : icon}
      {children}
    </button>
  )
})
