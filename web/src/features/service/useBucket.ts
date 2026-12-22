import { useQuery } from '@tanstack/react-query'
import { api, isApiError } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { ServiceContext } from './ServicePage'

/** Whether an answer says that the bucket is not created in this environment yet. */
export const notCreated = (error: unknown): boolean => isApiError(error) && error.status === 404

/** The bucket of a bucket service in this environment. It is asked often while something is under way. */
export function useBucket({ node, environment }: ServiceContext) {
  return useQuery({
    queryKey: keys.bucket(node.service.id, environment.id),
    queryFn: () => api.bucket(node.service.id, environment.id),
    retry: false,
    refetchInterval: ({ state: { data, status } }) => {
      if (data?.backup?.restoreState === 'running') return 2000
      // Not there, or nobody can say: that ends at any moment.
      return status === 'error' || (data && data.objects === undefined) ? 3000 : 60_000
    },
  })
}
