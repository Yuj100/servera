import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'

/** One change to a Redis key. What went wrong is said where it was asked for. */
export function useWriteKey(serviceId: string, envId: string) {
  const qc = useQueryClient()
  return useMutation({
    meta: { silent: true },
    mutationFn: (w: Parameters<typeof api.dbWriteKey>[2]) => api.dbWriteKey(serviceId, envId, w),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.database(serviceId, envId) }),
  })
}
