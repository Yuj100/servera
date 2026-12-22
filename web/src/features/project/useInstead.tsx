import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { PageError } from '@/components/ui/EmptyState'
import { errorMessage, isApiError } from '@/lib/api'
import { openingEnvironment, useProject } from '@/lib/queries'
import type { UUID } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { Gone } from './Gone'

/**
 * What a page of a project shows instead of itself: that the project or the environment in its address
 * is gone, or that it could not be read. What was read once stays while Servera does not answer.
 */
export function useInstead(projectId: UUID, envId: string | undefined): ReactNode {
  const navigate = useNavigate()
  const project = useProject(projectId)
  const failure = useFailure(project)
  const { data } = project
  const error = failure ?? project.error
  if (isApiError(error) && error.status === 404) return <Gone what="project" action="All Projects" onAction={() => void navigate({ to: '/', replace: true })} />
  if (!data) {
    return failure && <PageError className="h-full" title="This project could not open" message={errorMessage(failure)} onRetry={() => project.refetch()} />
  }
  if (!envId || data.environments.some((e) => e.id === envId)) return null
  // It may have been made a moment ago: the list that is on its way knows.
  if (project.isFetching && !project.isFetchedAfterMount) return null
  const first = openingEnvironment(data.environments)
  return (
    <Gone
      what="environment"
      action={first ? `Open ${first.name}` : 'Open Project'}
      onAction={() => void navigate({ to: '.', search: {}, replace: true })}
    />
  )
}
