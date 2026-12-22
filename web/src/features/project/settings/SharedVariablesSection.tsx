import { useCallback, useMemo } from 'react'
import { useEnvironmentChanges, usePatchSharedVariables, useSharedVariables } from '@/lib/queries'
import type { Environment, VariableChange } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import type { VariableList } from '../../variables/model'
import { Variables } from '../../variables/Variables'

/** The variables every service of an environment gets. The bar says, and switches, which environment. */
export function SharedVariablesSection({ projectId, initial: environment }: { projectId: string; environments: Environment[]; initial: Environment }) {
  const q = useSharedVariables(projectId, environment.id)
  // What waits is known per service: each has its own deployment to compare with.
  const changes = useEnvironmentChanges(projectId, environment.id)
  const { mutateAsync: send } = usePatchSharedVariables(projectId, environment.id, { silent: true })

  const known = !changes.isPending
  const list = useMemo<VariableList | undefined>(() => {
    if (!q.data || !known) return undefined
    const waiting: Record<string, VariableChange> = {}
    for (const s of changes.data?.services ?? []) for (const c of s.changes.shared) waiting[c.key] ??= c
    return { variables: q.data.variables, resolved: {}, unreadable: [], provided: [], changes: waiting }
  }, [q.data, changes.data, known])

  const { refetch } = q
  const { refetch: refetchChanges } = changes
  const settled = useCallback(() => Promise.all([refetch({ cancelRefetch: false }), refetchChanges({ cancelRefetch: false })]), [refetch, refetchChanges])

  const failure = useFailure(q)
  return (
    <>
      <h1 className="sr-only">Variables</h1>
      <Variables
        key={environment.id}
        scope={{ projectId, environmentId: environment.id }}
        list={list}
        error={failure}
        onRetry={() => q.refetch()}
        deployed={false}
        send={send}
        settled={settled}
      />
    </>
  )
}
