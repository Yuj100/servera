import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import { changesPill } from '@/features/project/changesPill'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'

/**
 * The foot of an import: the project it goes into and the one button, which says how much comes. It
 * stands where the pill of a project's changes does, and says a failure over its button as that does.
 */
export function ImportPill({
  project,
  count,
  run,
  onImport,
}: {
  /** The project's name, or a field for it. */
  project: ReactNode
  /** The services that come; without any there is nothing to import. */
  count: number
  run: { isPending: boolean; error: unknown; reset: () => void }
  /** Not given while something is in the way. */
  onImport?: () => void
}) {
  // It leaves with what was on it.
  const [said, setSaid] = useState('')
  if (run.error && errorMessage(run.error) !== said) setSaid(errorMessage(run.error))
  return (
    <div className={cn(changesPill, 'w-max gap-3')}>
      {project}
      <PopoverRoot open={!!run.error} onOpenChange={(open) => !open && run.reset()}>
        <PopoverTrigger asChild>
          <Button
            variant="primary"
            size="sm"
            loading={run.isPending}
            disabled={!onImport || count === 0}
            // What it opens is only why it did not work.
            aria-haspopup={undefined}
            aria-expanded={undefined}
            onClick={(e) => {
              // Tried again, what is open closes by itself.
              e.preventDefault()
              onImport?.()
            }}
            // Its words make room for the wait, so the pill keeps its width.
            className={cn('relative', run.isPending && 'text-transparent [&>svg]:absolute [&>svg]:text-accent-fg')}
          >
            {count > 0 ? `Import ${pluralize(count, 'Service')}` : 'Import'}
          </Button>
        </PopoverTrigger>
        {/* As far from the pill as others are from their button. */}
        <PopoverContent side="top" align="center" focusPanel label="Why it was not imported" className="mb-1.5 w-auto max-w-80 px-5 py-4">
          <p role="alert" className="text-body text-danger wrap-anywhere">
            {said}
          </p>
        </PopoverContent>
      </PopoverRoot>
    </div>
  )
}

export const ProjectName = ({ children }: { children: ReactNode }) => (
  <span className="flex min-w-0 gap-3 text-fg-muted">
    Project
    <span className="min-w-0 truncate font-medium text-fg">{children}</span>
  </span>
)
