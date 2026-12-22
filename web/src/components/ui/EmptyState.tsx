import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Button } from './Button'

/** What a place is for, and the first thing to do there (experience.md, "Writing"). */
export function EmptyState({
  icon,
  title,
  description,
  action,
  className,
}: {
  icon?: ReactNode
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-rise', className)}>
      {icon && <div className="mb-4 text-fg-subtle [&>svg]:size-7 [&>svg]:stroke-[1.5]">{icon}</div>}
      <h3 className="text-title font-semibold tracking-[-0.01em]">{title}</h3>
      {description && <p className="mt-1.5 max-w-sm text-body leading-relaxed text-fg-muted">{description}</p>}
      {action && <div className="mt-5 flex flex-wrap items-center justify-center gap-2">{action}</div>}
    </div>
  )
}

/** A list with nothing in it, inside a page that has more to show: one quiet line. */
export function EmptyRow({ children }: { children: ReactNode }) {
  return <p className="py-3 text-body text-fg-subtle">{children}</p>
}

/** Something in a form or a dialog went wrong. */
export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="rounded-control bg-danger-soft px-3 py-2.5 text-body whitespace-pre-line text-danger">
      {message}
      {onRetry && (
        <button type="button" onClick={onRetry} className="ml-2 font-medium underline underline-offset-2">
          Try Again
        </button>
      )}
    </div>
  )
}

/** A page, or a large part of one, that could not be read: what happened, and one way on. */
export function PageError({ title = 'Servera did not answer', message, onRetry, className }: { title?: string; message?: string; onRetry?: () => void; className?: string }) {
  return (
    <div role="alert" className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-appear', className)}>
      <h3 className="text-title font-semibold tracking-[-0.01em]">{title}</h3>
      {message && <p className="mt-1.5 max-w-md text-body leading-relaxed whitespace-pre-line text-fg-muted">{message}</p>}
      {onRetry && (
        <Button className="mt-5" onClick={onRetry}>
          Try Again
        </Button>
      )}
    </div>
  )
}
