import { Button } from '@/components/ui/Button'
import { EmptyState } from '@/components/ui/EmptyState'

/** What an address names is not there any more. It says so, and never shows something else in its place. */
export function Gone({ what, action, onAction }: { what: string; action: string; onAction: () => void }) {
  return (
    <EmptyState
      className="h-full"
      title={`This ${what} is not here`}
      description="It may have been deleted."
      action={
        <Button variant="primary" onClick={onAction}>
          {action}
        </Button>
      }
    />
  )
}
