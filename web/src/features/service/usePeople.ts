import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys, meQuery, useProject } from '@/lib/queries'
import type { Deployment } from '@/lib/types'

/** Who asked for a deployment, as the workspace names them; "you" for oneself. Read only when somebody else did. */
export function usePeople(projectId: string, deployments: Deployment[]): (d: Deployment) => string | undefined {
  const me = useQuery(meQuery).data?.user.id
  const workspace = useProject(projectId).data?.project.workspaceId
  const others = !!me && deployments.some((d) => d.triggeredBy && d.triggeredBy !== me)
  const members = useQuery({
    queryKey: keys.workspaceMembers(workspace ?? ''),
    queryFn: () => api.members(workspace!),
    enabled: !!workspace && others,
    staleTime: 5 * 60_000,
    meta: { silent: true },
  })
  return (d) => (!d.triggeredBy ? undefined : d.triggeredBy === me ? 'you' : members.data?.members.find((m) => m.userId === d.triggeredBy)?.name)
}
