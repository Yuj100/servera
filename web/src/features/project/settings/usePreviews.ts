import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { PreviewSettings, ProjectPreviews, PullRequestPreview, UUID } from '@/lib/types'

/** The previews of a project's pull requests and how they are made; pull requests come and go by themselves. */
export const usePreviews = (projectId: UUID) => useQuery({ queryKey: keys.previews(projectId), queryFn: () => api.previews(projectId), refetchInterval: 15_000 })

/** Every change answers with the whole, and may have made or deleted environments. */
function useTaken(projectId: UUID) {
  const qc = useQueryClient()
  return (d: ProjectPreviews) => {
    qc.setQueryData(keys.previews(projectId), d)
    void qc.invalidateQueries({ queryKey: keys.project(projectId), exact: true })
  }
}

/** `silent`: the caller shows a failure itself. */
export function useSetPreviews(projectId: UUID, { silent = false } = {}) {
  const taken = useTaken(projectId)
  return useMutation({ mutationFn: (s: PreviewSettings) => api.setPreviews(projectId, s), meta: { silent }, onSuccess: taken })
}

/** Looks at the pull requests now. */
export function useSyncPreviews(projectId: UUID) {
  const taken = useTaken(projectId)
  return useMutation({ mutationFn: () => api.syncPreviews(projectId), onSuccess: taken })
}

/** Lets a fork's pull request run at the commit that was shown, never "whatever is newest" (ADR 0059). */
export function useApprovePreview(projectId: UUID) {
  const taken = useTaken(projectId)
  // The dialog shows a failure itself.
  return useMutation({ mutationFn: (p: PullRequestPreview) => api.approvePreview(projectId, p.id, p.headSha), meta: { silent: true }, onSuccess: taken })
}
