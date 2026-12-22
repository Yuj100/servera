import { Button } from '@/components/ui/Button'
import { EmptyState } from '@/components/ui/EmptyState'

/** What an address names is not there any more. It says so, and never shows something else in its place. */
export function Gone({ what, was = 'deleted', action, onAction }: { what: string; was?: 'deleted' | 'removed'; action: string; onAction: () => void }) {
  return (
    <EmptyState
      page
      title={`This ${what} is not here`}
      description={`It may have been ${was}.`}
      action={
        <Button variant="primary" onClick={onAction}>
          {action}
        </Button>
      }
    />
  )
}
