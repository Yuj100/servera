import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { readProblem } from './problem'

/** What a database said when it refused: what happened, then what else it tells. */
export function Refused({ error, className }: { error: unknown; className?: string }) {
  const { text, more } = readProblem(errorMessage(error))
  return (
    <span role="alert" className={cn('block text-caption break-words whitespace-pre-line text-danger', className)}>
      {text}
      {more && <span className="block text-fg-muted">{more}</span>}
    </span>
  )
}
