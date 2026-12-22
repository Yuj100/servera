import type { ReactNode } from 'react'
import { Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { whyUnread } from '@/lib/away'
import { useAgain } from '@/lib/useAgain'

/** A part of a page that could not be read, as a row in its place: what, why, and one way on. */
export function Unread({ title, lead, error, onRetry }: { title: string; lead?: ReactNode; error: unknown; onRetry: () => unknown }) {
  const [trying, again] = useAgain(onRetry)
  return (
    <div role="alert">
      <Row lead={lead} title={title} note={whyUnread(error)} tone="danger">
        <Button size="sm" loading={trying} onClick={again}>
          Try Again
        </Button>
      </Row>
    </div>
  )
}
