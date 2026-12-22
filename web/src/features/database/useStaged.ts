import { useQueryClient } from '@tanstack/react-query'
import { keys } from '@/lib/queries'
import type { ServiceContext } from '../service/ServicePage'

/** After a change to the database's configuration that the server made: it waits for a deploy, and says so at once. */
export function useStaged({ node, environment, projectId, markPending }: ServiceContext) {
  const qc = useQueryClient()
  return () => {
    markPending()
    void qc.invalidateQueries({ queryKey: keys.canvas(projectId, environment.id) })
    void qc.invalidateQueries({ queryKey: keys.serviceScoped(node.service.id, environment.id) })
  }
}
