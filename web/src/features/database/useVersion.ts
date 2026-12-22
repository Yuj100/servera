import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import { isRebuilding } from './versions'

/** What the database says it runs. It is asked itself, so only while it runs, and not for viewers. */
export function useVersion({ node, environment, projectId }: ServiceContext) {
  const { service, deployment } = node
  const allowed = useCanDeploy(projectId)
  return useQuery({
    queryKey: keys.dbVersion(service.id, environment.id),
    queryFn: () => api.dbVersion(service.id, environment.id),
    enabled: allowed && !!service.database && deployment?.status === 'active',
    refetchInterval: (q) => (q.state.data && 'rebuild' in q.state.data && isRebuilding(q.state.data.rebuild) ? 2000 : false),
  })
}
