import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '@/lib/api'
import { isRepoRef, repoName } from '@/lib/github'
import { keys } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { useSettings } from './useSettings'

const none: never[] = []

/** The repository's folders, read once a field that suggests them is entered. */
export function useRepoTree() {
  const { config } = useSettings()
  const { current: workspace } = useWorkspace()
  const [wanted, setWanted] = useState(false)
  const repo = repoName(config.source.repo)
  const branch = config.source.branch ?? ''
  const { data } = useQuery({
    queryKey: keys.gitTree(repo, branch, workspace?.id ?? ''),
    queryFn: () => api.gitTree(repo, branch, workspace?.id as string),
    enabled: wanted && isRepoRef(repo) && !!workspace,
    staleTime: 60_000,
    retry: false,
  })
  return { folders: data?.folders ?? none, note: data?.truncated ? 'Only part of this repository was listed.' : undefined, read: () => setWanted(true) }
}
