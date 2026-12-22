import { Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { errorMessage } from '@/lib/api'

/** A list that could not be read, as a row in its place: why, and one way on. */
export function Unread({ title, error, busy, onRetry }: { title: string; error: unknown; busy: boolean; onRetry: () => unknown }) {
  return (
    <Row title={title} note={errorMessage(error)} tone="danger">
      <Button size="sm" loading={busy} onClick={() => void onRetry()}>
        Try Again
      </Button>
    </Row>
  )
}
