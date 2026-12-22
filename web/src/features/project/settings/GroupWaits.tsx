import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { Skeleton } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'

/** A group whose rows are not read yet, or cannot be: the rest of the page does without it. */
export function GroupWaits({ title, error, onRetry }: { title: string; error: unknown; onRetry: () => void }) {
  return (
    <Group title={title}>
      {error ? (
        <Row title={`${title} cannot be read`} note={errorMessage(error)} tone="danger">
          <Button size="sm" onClick={onRetry}>
            Try Again
          </Button>
        </Row>
      ) : (
        <Row title={<Skeleton className="h-3 w-32 animate-appear" />} />
      )}
    </Group>
  )
}
