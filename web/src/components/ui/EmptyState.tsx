import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Button } from './Button'

/** What a place is for, and the first thing to do there (experience.md, "Writing"). */
export function EmptyState({
  title,
  description,
  action,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-rise', className)}>
      <h3 className="text-title font-semibold tracking-[-0.01em]">{title}</h3>
      {description && <p className="mt-1.5 max-w-sm text-body leading-relaxed text-fg-muted">{description}</p>}
      {action && <div className="mt-5 flex flex-wrap items-center justify-center gap-2">{action}</div>}
    </div>
  )
}

/** Something in a form or a dialog went wrong. */
export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="text-body whitespace-pre-line text-danger">
      {message}
      {onRetry && (
        <button type="button" onClick={onRetry} className="ml-2 font-medium underline underline-offset-2">
          Try Again
        </button>
      )}
    </div>
  )
}

/**
 * A page, or a large part of one, that could not be read: what happened, and one way on. The button is
 * busy for as long as what `onRetry` returns.
 */
export function PageError({ title = 'Servera did not answer', message, onRetry, className }: { title?: string; message?: string; onRetry?: () => unknown; className?: string }) {
  const [trying, setTrying] = useState(false)
  const again = async () => {
    setTrying(true)
    try {
      await onRetry?.()
    } finally {
      setTrying(false)
    }
  }
  return (
    <div role="alert" className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-appear', className)}>
      <h3 className="text-title font-semibold tracking-[-0.01em]">{title}</h3>
      {message && <p className="mt-1.5 max-w-md text-body leading-relaxed whitespace-pre-line text-fg-muted">{message}</p>}
      {onRetry && (
        <Button className="mt-5" loading={trying} onClick={() => void again()}>
          Try Again
        </Button>
      )}
    </div>
  )
}
