import type { ReactNode } from 'react'
import { errorMessage } from '@/lib/api'
import { isAway, whyUnread } from '@/lib/away'
import { cn } from '@/lib/cn'
import { useAgain } from '@/lib/useAgain'
import { Button } from './Button'

/** In the middle of the window under the bar, whatever the page keeps above it: all that is said instead of a page stands at one height. */
const instead = 'pointer-events-none absolute inset-0 *:pointer-events-auto'

/** What a place is for, and the first thing to do there (experience.md, "Writing"). */
export function EmptyState({
  title,
  description,
  action,
  page,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
  /** It stands in the page's place. */
  page?: boolean
  className?: string
}) {
  return (
    <div className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-rise', page && instead, className)}>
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
 * A page, or a large part of one, that could not be read: what happened, and one way on. When nobody
 * answered, that is what happened, whatever was asked. The button is busy for as long as what `onRetry`
 * returns. `page`: it stands in the page's place, which the bar has named; a part of one has its own title.
 */
export function PageError({ title = 'This could not be read', error, message = error ? errorMessage(error) : undefined, onRetry, page, className }: { title?: string; error?: unknown; /** What the error says, in better words. */ message?: string; onRetry?: () => unknown; page?: boolean; className?: string }) {
  const [trying, again] = useAgain(onRetry)
  return (
    <div role="alert" className={cn('flex flex-col items-center justify-center px-6 py-16 text-center animate-appear', page && instead, className)}>
      <h3 className="text-title font-semibold tracking-[-0.01em]">{isAway(error) ? whyUnread(error) : title}</h3>
      {message && !isAway(error) && <p className="mt-1.5 max-w-md text-body leading-relaxed whitespace-pre-line text-fg-muted">{message}</p>}
      {onRetry && (
        <Button className="mt-5" loading={trying} onClick={again}>
          Try Again
        </Button>
      )}
    </div>
  )
}
