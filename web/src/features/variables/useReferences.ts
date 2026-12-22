import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { withNames } from '@/lib/references'
import type { References, Variable } from '@/lib/types'

/** Whose variables they are: a service's in an environment, or without one those its services share. */
export interface VariableScope {
  projectId: string
  environmentId: string
  serviceId?: string
}

/** What a value in the scope can lead to, by name, with the names its list holds right now. */
export function useReferences(scope: VariableScope, variables: Variable[] | undefined): { refs?: References; settled: boolean } {
  const q = useQuery({
    queryKey: keys.references(scope.projectId, scope.environmentId),
    queryFn: () => api.references(scope.projectId, scope.environmentId),
    staleTime: 15_000,
  })
  const refs = useMemo(() => q.data && withNames(q.data, scope.serviceId, variables?.map((v) => v.key) ?? []), [q.data, scope.serviceId, variables])
  return { refs, settled: !q.isPending }
}
