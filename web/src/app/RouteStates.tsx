import { useNavigate, type ErrorComponentProps } from '@tanstack/react-router'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'

export function NotFound() {
  const navigate = useNavigate()
  return (
    <EmptyState
      className="h-full"
      title="Nothing is here"
      description="It was moved or deleted, or the address has a typo."
      action={
        <Button variant="primary" onClick={() => void navigate({ to: '/' })}>
          Go to Projects
        </Button>
      }
    />
  )
}

export function RouteError({ error, reset }: ErrorComponentProps) {
  return <PageError className="h-full" title="This page could not open" message={errorMessage(error)} onRetry={reset} />
}
